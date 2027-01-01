// Package notify is the notification service (#26): push notifications for
// order updates and rider offers, SMS/WhatsApp/email (simulated until
// providers are chosen), marketing campaigns only to people who opted in
// (with an unsubscribe link), in-app chat (customer and rider on an order;
// anyone and support) and masked calls.
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify/notifydb"
)

// Kafka topics.
const (
	TopicOrderPlaced        = "order.placed"
	TopicOrderStatusChanged = "order.status_changed"
	TopicOffersChanged      = "dispatch.offers_changed"
	// TopicTicket carries complaint decisions from orders (#27).
	TopicTicket = "order.ticket"
	// TopicTip carries tips added after delivery (#28).
	TopicTip = "order.tip"
	// TopicPurchase carries memberships bought, refunded and about to end (#40).
	TopicPurchase = "customer.purchase"
	// TopicShift carries reminders and cancellations of booked rider shifts (#50).
	TopicShift = "dispatch.shift"
	// TopicLevel carries changes of a rider's level (#51).
	TopicLevel = "dispatch.level"
	// TopicChat tells the realtime gateway a chat message is waiting.
	TopicChat = "notify.chat"
)

// Publisher sends Kafka messages (events.Publisher).
type Publisher interface {
	Publish(ctx context.Context, topic, key string, v any) error
}

// Config holds the service's settings.
type Config struct {
	// Signs unsubscribe links. Required in production.
	UnsubscribeSecret []byte
	// Where unsubscribe links point, e.g. https://api.example.in
	PublicURL string
	// The number customers and riders dial for a masked call.
	MaskedNumber string
}

// Service sends notifications and runs chat.
type Service struct {
	pool     *pgxpool.Pool
	q        *notifydb.Queries
	push     Pusher
	text     Texter
	contacts Contacts
	pub      Publisher
	cfg      Config
	log      *slog.Logger
	now      func() time.Time
}

// NewService wires the service. pub may be nil (no live chat updates).
func NewService(pool *pgxpool.Pool, push Pusher, text Texter, contacts Contacts, pub Publisher, cfg Config, log *slog.Logger) *Service {
	return &Service{pool: pool, q: notifydb.New(pool), push: push, text: text, contacts: contacts, pub: pub, cfg: cfg, log: log, now: time.Now}
}

// Error is a failure the client can act on.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

var (
	errNotFound  = &Error{http.StatusNotFound, "not_found", "not found"}
	errForbidden = &Error{http.StatusForbidden, "forbidden", "you can't see this conversation"}
)

// ---- Order events ----------------------------------------------------------

type orderEvent struct {
	OrderID       uuid.UUID  `json:"order_id"`
	Code          string     `json:"code"`
	Status        string     `json:"status"`
	CustomerID    uuid.UUID  `json:"customer_id"`
	RestaurantID  uuid.UUID  `json:"restaurant_id"`
	RiderID       *uuid.UUID `json:"rider_id,omitempty"`
	Fault         string     `json:"fault"`
	RefundPaise   int64      `json:"refund_paise"`
	TotalPaise    int64      `json:"total_paise"`
	PaymentStatus string     `json:"payment_status"`
	Fulfilment    string     `json:"fulfilment"`
	PartyID       *uuid.UUID `json:"party_id"`
	At            time.Time  `json:"at"`
}

type offerEvent struct {
	RiderID uuid.UUID `json:"rider_id"`
	OrderID uuid.UUID `json:"order_id"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// Old events (a new consumer reading history, or a long outage) update the
// records but don't notify: news that late helps nobody.
const (
	staleOrderNews = 2 * time.Hour
	staleOffer     = 2 * time.Minute
)

type tipEvent struct {
	OrderID     uuid.UUID `json:"order_id"`
	Code        string    `json:"code"`
	RiderID     uuid.UUID `json:"rider_id"`
	AmountPaise int64     `json:"amount_paise"`
	At          time.Time `json:"at"`
}

// ist is India Standard Time, for the hours of a shift.
var ist = time.FixedZone("IST", 5*3600+1800)

type shiftEvent struct {
	Reason   string    `json:"reason"` // soon, cancelled
	Ref      uuid.UUID `json:"ref"`
	RiderID  uuid.UUID `json:"rider_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type levelEvent struct {
	RiderID uuid.UUID `json:"rider_id"`
	Level   string    `json:"level"`
	Up      bool      `json:"up"`
	At      time.Time `json:"at"`
}

// levelNames is each rider level in the three languages.
var levelNames = map[string]map[string]string{
	"bronze": {"en": "Bronze", "bn": "ব্রোঞ্জ", "hi": "ब्रॉन्ज़"},
	"silver": {"en": "Silver", "bn": "সিলভার", "hi": "सिल्वर"},
	"gold":   {"en": "Gold", "bn": "গোল্ড", "hi": "गोल्ड"},
}

type ticketEvent struct {
	Action      string    `json:"action"`
	TicketID    uuid.UUID `json:"ticket_id"`
	OrderID     uuid.UUID `json:"order_id"`
	Code        string    `json:"code"`
	CustomerID  uuid.UUID `json:"customer_id"`
	Status      string    `json:"status"`
	RefundPaise int64     `json:"refund_paise"`
	RefundTo    string    `json:"refund_to"`
	Note        string    `json:"note"`
	At          time.Time `json:"at"`
}

var kolkata = time.FixedZone("IST", 5*3600+1800)

type purchaseEvent struct {
	Event       string     `json:"event"`
	Kind        string     `json:"kind"`
	ID          uuid.UUID  `json:"id"`
	CustomerID  uuid.UUID  `json:"customer_id"`
	AmountPaise int64      `json:"amount_paise"`
	RefundTo    string     `json:"refund_to"`
	Name        string     `json:"name"`
	Code        string     `json:"code"`
	EndsAt      *time.Time `json:"ends_at"`
	At          time.Time  `json:"at"`
}

// onPurchase tells the customer about their membership: bought, refunded, or
// ending in a few days (it never renews by itself).
func (s *Service) onPurchase(ctx context.Context, e purchaseEvent) error {
	tmpl := e.Kind + "." + e.Event
	if _, ok := templates[tmpl]; !ok || (!e.At.IsZero() && s.now().Sub(e.At) > staleOrderNews) || !s.prefs(ctx, e.CustomerID).OrderPush {
		return nil
	}
	vars := func(locale string) map[string]string {
		v := map[string]string{"name": e.Name, "code": e.Code, "amount": rupees(e.AmountPaise)}
		if e.EndsAt != nil {
			v["date"] = e.EndsAt.In(kolkata).Format("02/01/2006")
			v["time"] = e.EndsAt.In(kolkata).Format("02/01/2006, 3:04 PM")
		}
		if e.Kind == "party" && e.Event == "cancelled" && e.AmountPaise == 0 {
			v["text"] = ""
		} else if e.Kind == "party" && e.Event == "cancelled" {
			v["text"] = render("refund", locale, map[string]string{"amount": rupees(e.AmountPaise)}).Body
		} else if e.Event == "refunded" {
			key := "refund.source"
			if e.RefundTo == "wallet" {
				key = "refund.wallet"
			}
			v["text"] = render(key, locale, map[string]string{"amount": rupees(e.AmountPaise)}).Body
		}
		return v
	}
	dedupe := tmpl + ":" + e.ID.String()
	if tmpl == "party.quoted" { // a restaurant can send a second price
		dedupe += ":" + e.At.UTC().Format(time.RFC3339)
	}
	_, err := s.send(ctx, outgoing{user: e.CustomerID, app: "customer", channel: "push", kind: "order", template: tmpl, vars: vars,
		data: map[string]string{"type": e.Kind, "id": e.ID.String()}, dedupe: dedupe})
	return err
}

// onTicket tells the customer how their complaint was decided.
func (s *Service) onTicket(ctx context.Context, e ticketEvent) error {
	if e.Action != "resolved" || (!e.At.IsZero() && s.now().Sub(e.At) > staleOrderNews) {
		return nil
	}
	tmpl := "ticket.closed"
	if e.RefundPaise > 0 {
		tmpl = "ticket.refunded"
	}
	vars := func(locale string) map[string]string {
		v := map[string]string{"code": e.Code, "text": e.Note}
		if e.RefundPaise > 0 {
			key := "refund.source"
			if e.RefundTo == "wallet" {
				key = "refund.wallet"
			}
			v["text"] = render(key, locale, map[string]string{"amount": rupees(e.RefundPaise)}).Body
			if e.Note != "" && e.Note != "Refunded automatically." {
				v["text"] = e.Note + " " + v["text"]
			}
		}
		return v
	}
	o := outgoing{user: e.CustomerID, app: "customer", channel: "push", kind: "order", template: tmpl, vars: vars,
		data: map[string]string{"type": "ticket", "order_id": e.OrderID.String()}, orderID: &e.OrderID,
		dedupe: "ticket:" + e.TicketID.String()}
	if !s.prefs(ctx, e.CustomerID).OrderPush {
		return nil
	}
	_, err := s.send(ctx, o)
	return err
}

// HandleMessage acts on one Kafka message. Notifications are best effort:
// unreadable messages are logged and skipped, database errors retried.
func (s *Service) HandleMessage(ctx context.Context, topic string, value []byte) error {
	switch topic {
	case TopicOrderPlaced, TopicOrderStatusChanged:
		var e orderEvent
		if err := json.Unmarshal(value, &e); err != nil || e.OrderID == uuid.Nil {
			s.log.Warn("notify: bad order event", "err", err)
			return nil
		}
		return s.onOrder(ctx, e)
	case TopicTicket:
		var e ticketEvent
		if err := json.Unmarshal(value, &e); err != nil || e.OrderID == uuid.Nil {
			s.log.Warn("notify: bad ticket event", "err", err)
			return nil
		}
		return s.onTicket(ctx, e)
	case TopicPurchase:
		var e purchaseEvent
		if err := json.Unmarshal(value, &e); err != nil || e.ID == uuid.Nil || e.CustomerID == uuid.Nil {
			s.log.Warn("notify: bad purchase event", "err", err)
			return nil
		}
		return s.onPurchase(ctx, e)
	case TopicTip:
		var e tipEvent
		if err := json.Unmarshal(value, &e); err != nil || e.OrderID == uuid.Nil || e.RiderID == uuid.Nil {
			s.log.Warn("notify: bad tip event", "err", err)
			return nil
		}
		if !e.At.IsZero() && s.now().Sub(e.At) > staleOrderNews {
			return nil
		}
		_, err := s.send(ctx, outgoing{user: e.RiderID, app: "rider", channel: "push", kind: "order", template: "tip.received",
			vars: func(string) map[string]string {
				return map[string]string{"code": e.Code, "amount": rupees(e.AmountPaise)}
			},
			data: map[string]string{"type": "tip", "order_id": e.OrderID.String()}, dedupe: "tip:" + e.OrderID.String(), orderID: &e.OrderID})
		return err
	case TopicShift:
		var e shiftEvent
		if err := json.Unmarshal(value, &e); err != nil || e.RiderID == uuid.Nil || (e.Reason != "soon" && e.Reason != "cancelled") {
			s.log.Warn("notify: bad shift event", "err", err)
			return nil
		}
		if !e.StartsAt.After(s.now()) {
			return nil // the shift is on, or over
		}
		_, err := s.send(ctx, outgoing{user: e.RiderID, app: "rider", channel: "push", kind: "order", template: "shift." + e.Reason,
			vars: func(string) map[string]string {
				from, to := e.StartsAt.In(ist), e.EndsAt.In(ist)
				return map[string]string{"date": from.Format("02/01"), "from": from.Format("15:04"), "to": to.Format("15:04")}
			},
			data: map[string]string{"type": "shift"}, dedupe: "shift:" + e.Reason + ":" + e.Ref.String() + ":" + e.StartsAt.UTC().Format(time.RFC3339)})
		return err
	case TopicLevel:
		var e levelEvent
		if err := json.Unmarshal(value, &e); err != nil || e.RiderID == uuid.Nil || levelNames[e.Level] == nil {
			s.log.Warn("notify: bad level event", "err", err)
			return nil
		}
		if s.now().Sub(e.At) > 24*time.Hour {
			return nil
		}
		key := "level.down"
		if e.Up {
			key = "level.up"
		}
		_, err := s.send(ctx, outgoing{user: e.RiderID, app: "rider", channel: "push", kind: "order", template: key,
			vars: func(l string) map[string]string { return map[string]string{"level": levelNames[e.Level][l]} },
			data: map[string]string{"type": "level"}, dedupe: "level:" + e.RiderID.String() + ":" + e.At.UTC().Format(time.RFC3339)})
		return err
	case TopicOffersChanged:
		var e offerEvent
		if err := json.Unmarshal(value, &e); err != nil {
			s.log.Warn("notify: bad offer event", "err", err)
			return nil
		}
		if e.Reason == "offered" && (e.At.IsZero() || s.now().Sub(e.At) < staleOffer) {
			_, err := s.send(ctx, outgoing{user: e.RiderID, app: "rider", channel: "push", kind: "offer", template: "offer.new",
				data: map[string]string{"type": "offer", "order_id": e.OrderID.String()}, dedupe: "offer:" + e.OrderID.String() + ":" + e.RiderID.String(), orderID: &e.OrderID})
			return err
		}
	}
	return nil
}

func (s *Service) onOrder(ctx context.Context, e orderEvent) error {
	at := e.At
	if at.IsZero() {
		at = s.now()
	}
	rider := uuid.NullUUID{}
	if e.RiderID != nil {
		rider = uuid.NullUUID{UUID: *e.RiderID, Valid: true}
	}
	if err := s.q.UpsertOrder(ctx, notifydb.UpsertOrderParams{OrderID: e.OrderID, Code: e.Code, CustomerID: e.CustomerID, RestaurantID: e.RestaurantID,
		RiderID: rider, Status: e.Status, UpdatedAt: at}); err != nil {
		return err
	}
	if s.now().Sub(at) > staleOrderNews {
		return nil
	}
	tmpl := ""
	switch e.Status {
	case "accepted", "picked_up", "delivered", "rejected":
		tmpl = "order." + e.Status
		if e.Status == "delivered" && e.Fulfilment == "pickup" {
			tmpl = "order.collected"
		}
	case "ready":
		if e.Fulfilment != "pickup" {
			return nil // the rider's news, not the customer's
		}
		tmpl = "order.ready"
	case "cancelled":
		if e.Fault == "customer" {
			return nil // they cancelled it themselves (or never paid): no need to tell them
		}
		tmpl = "order.cancelled"
	default:
		return nil
	}
	if tmpl == "order.accepted" && e.PartyID != nil {
		tmpl = "party.cooking"
	}
	vars := func(locale string) map[string]string {
		v := map[string]string{"code": e.Code}
		if tmpl == "order.cancelled" || tmpl == "order.rejected" {
			refund := e.RefundPaise
			if refund == 0 && e.PaymentStatus == "refunded" {
				refund = e.TotalPaise
			}
			if refund > 0 {
				v["text"] = render("refund", locale, map[string]string{"amount": rupees(refund)}).Body
			} else {
				v["text"] = render("no_refund", locale, nil).Body
			}
		}
		return v
	}
	prefs := s.prefs(ctx, e.CustomerID)
	o := outgoing{user: e.CustomerID, app: "customer", kind: "order", template: tmpl, vars: vars,
		data: map[string]string{"type": "order", "order_id": e.OrderID.String()}, orderID: &e.OrderID}
	sent := false
	if prefs.OrderPush {
		o.channel, o.dedupe = "push", "order:"+e.OrderID.String()+":"+e.Status+":push"
		var err error
		if sent, err = s.send(ctx, o); err != nil {
			return err
		}
	}
	// Bad news must reach them: by SMS when the app can't.
	if !sent && prefs.OrderSms && (tmpl == "order.cancelled" || tmpl == "order.rejected") {
		o.channel, o.dedupe = "sms", "order:"+e.OrderID.String()+":"+e.Status+":sms"
		if _, err := s.send(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

// prefs returns a user's preferences, or the defaults (order updates on,
// marketing off) when they never changed them.
func (s *Service) prefs(ctx context.Context, user uuid.UUID) notifydb.NotifyPreference {
	p, err := s.q.GetPreferences(ctx, user)
	if err != nil {
		return notifydb.NotifyPreference{UserID: user, Locale: "en", OrderPush: true, OrderSms: true}
	}
	return p
}

// ---- Sending ---------------------------------------------------------------

type outgoing struct {
	user     uuid.UUID
	app      string // for push: which app's devices
	channel  string // push, sms, whatsapp, email
	kind     string // order, chat, offer, marketing
	template string
	vars     func(locale string) map[string]string
	// Marketing content written by staff, by locale (instead of a template).
	content map[string]text
	data    map[string]string
	dedupe  string
	orderID *uuid.UUID
	// Marketing only.
	campaignID *uuid.UUID
	contact    *Contact
	locale     string
}

func (o outgoing) render(locale string) text {
	if o.content != nil {
		t, ok := o.content[locale]
		if !ok || t.Body == "" {
			t = o.content["en"]
		}
		return t
	}
	var v map[string]string
	if o.vars != nil {
		v = o.vars(locale)
	}
	return render(o.template, locale, v)
}

// send delivers one message to one person and logs it. It returns false
// when there was nowhere to send it (no device, no phone).
func (s *Service) send(ctx context.Context, o outgoing) (bool, error) {
	if o.channel == "push" {
		return s.sendPush(ctx, o)
	}
	c := o.contact
	if c == nil {
		got, err := s.contacts.Contacts(ctx, []uuid.UUID{o.user})
		if err != nil {
			return false, err
		}
		v, ok := got[o.user]
		if !ok {
			return false, nil
		}
		c = &v
	}
	if (o.channel == "email" && c.Email == "") || (o.channel != "email" && c.Phone == "") {
		return false, nil
	}
	locale := o.locale
	if locale == "" {
		locale = s.prefs(ctx, o.user).Locale
	}
	t := o.render(locale)
	if o.kind == "marketing" {
		t.Body += "\n" + render("unsubscribe", locale, map[string]string{"text": s.UnsubscribeURL(o.user, o.channel)}).Body
	}
	status := "sent"
	if s.text.Simulated() {
		status = "simulated"
	}
	id, err := s.log1(ctx, o, t, status)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil // already sent for this event
	}
	if err != nil {
		return false, err
	}
	if err := s.text.Send(ctx, o.channel, *c, t.Title, t.Body); err != nil {
		s.log.Warn("notify: send failed", "channel", o.channel, "err", err)
		return false, s.q.SetMessageStatus(ctx, notifydb.SetMessageStatusParams{ID: id, Status: "failed", Error: trim(err.Error(), 300)})
	}
	return true, nil
}

func (s *Service) sendPush(ctx context.Context, o outgoing) (bool, error) {
	devices, err := s.q.DevicesFor(ctx, notifydb.DevicesForParams{UserIds: []uuid.UUID{o.user}, App: o.app})
	if err != nil || len(devices) == 0 {
		return false, err
	}
	msgs := make([]PushMessage, len(devices))
	for i, d := range devices {
		t := o.render(d.Locale)
		msgs[i] = PushMessage{Token: d.Token, Title: t.Title, Body: t.Body, Data: o.data}
	}
	status := "sent"
	if s.push.Simulated() {
		status = "simulated"
	}
	id, err := s.log1(ctx, o, text{msgs[0].Title, msgs[0].Body}, status)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	res, err := s.push.Push(ctx, msgs)
	if err != nil {
		s.log.Warn("notify: push failed", "err", err)
		return false, s.q.SetMessageStatus(ctx, notifydb.SetMessageStatusParams{ID: id, Status: "failed", Error: trim(err.Error(), 300)})
	}
	ok := false
	var last error
	for i, r := range res {
		switch {
		case r.Gone:
			_ = s.q.DeleteDeviceToken(ctx, msgs[i].Token)
		case r.Err != nil:
			last = r.Err
		default:
			ok = true
		}
	}
	if !ok {
		msg := "no device took it"
		if last != nil {
			msg = last.Error()
		}
		return false, s.q.SetMessageStatus(ctx, notifydb.SetMessageStatusParams{ID: id, Status: "failed", Error: trim(msg, 300)})
	}
	return true, nil
}

func (s *Service) log1(ctx context.Context, o outgoing, t text, status string) (int64, error) {
	p := notifydb.InsertMessageParams{UserID: o.user, Channel: o.channel, Kind: o.kind, Template: o.template, Title: t.Title, Body: trim(t.Body, 2000), Status: status}
	if p.Template == "" {
		p.Template = o.kind
	}
	if o.orderID != nil {
		p.OrderID = uuid.NullUUID{UUID: *o.orderID, Valid: true}
	}
	if o.campaignID != nil {
		p.CampaignID = uuid.NullUUID{UUID: *o.campaignID, Valid: true}
	}
	if o.dedupe != "" {
		p.Dedupe = pgtype.Text{String: o.dedupe, Valid: true}
	}
	return s.q.InsertMessage(ctx, p)
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- Unsubscribe links -----------------------------------------------------

func (s *Service) sign(user uuid.UUID, channel string) string {
	m := hmac.New(sha256.New, s.cfg.UnsubscribeSecret)
	fmt.Fprintf(m, "%s|%s", user, channel)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// UnsubscribeURL is the one-tap link on every marketing message.
func (s *Service) UnsubscribeURL(user uuid.UUID, channel string) string {
	v := url.Values{"u": {user.String()}, "c": {channel}, "s": {s.sign(user, channel)}}
	return s.cfg.PublicURL + "/v1/notify/unsubscribe?" + v.Encode()
}

// Unsubscribe turns a marketing channel off from a signed link.
func (s *Service) Unsubscribe(ctx context.Context, user uuid.UUID, channel, sig string) error {
	switch channel {
	case "push", "sms", "whatsapp", "email", "all":
	default:
		return errNotFound
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(user, channel))) {
		return errNotFound
	}
	before := s.GetPreferences(ctx, user)
	if err := s.q.Unsubscribe(ctx, notifydb.UnsubscribeParams{UserID: user, Channel: channel}); err != nil {
		return err
	}
	return s.recordConsent(ctx, user, before, s.GetPreferences(ctx, user), "unsubscribe_link")
}
