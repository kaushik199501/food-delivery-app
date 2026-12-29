package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

type recPush struct {
	mu   sync.Mutex
	sent []PushMessage
	gone map[string]bool
}

func (p *recPush) Push(_ context.Context, msgs []PushMessage) ([]PushResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]PushResult, len(msgs))
	for i, m := range msgs {
		if p.gone[m.Token] {
			out[i] = PushResult{Gone: true, Err: errors.New("gone")}
			continue
		}
		p.sent = append(p.sent, m)
	}
	return out, nil
}
func (p *recPush) Simulated() bool { return false }
func (p *recPush) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.sent)
}

type recText struct {
	mu   sync.Mutex
	sent []string
}

func (t *recText) Send(_ context.Context, channel string, c Contact, _, body string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sent = append(t.sent, channel+"|"+c.Phone+"|"+body)
	return nil
}
func (t *recText) Simulated() bool { return true }

type fakeContacts map[uuid.UUID]Contact

func (f fakeContacts) Contacts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]Contact, error) {
	out := map[uuid.UUID]Contact{}
	for _, id := range ids {
		if c, ok := f[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

type recPub struct {
	mu  sync.Mutex
	evs []map[string]any
}

func (p *recPub) Publish(_ context.Context, _ string, _ string, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evs = append(p.evs, v.(map[string]any))
	return nil
}

type fixture struct {
	s     *Service
	push  *recPush
	text  *recText
	pub   *recPub
	pool  *pgxpool.Pool
	cust  uuid.UUID
	rider uuid.UUID
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE notify.devices, notify.preferences, notify.orders, notify.campaigns, notify.messages,
		notify.chat_messages, notify.chat_threads, notify.calls RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}
	f := &fixture{push: &recPush{gone: map[string]bool{}}, text: &recText{}, pub: &recPub{}, pool: pool, cust: uuid.New(), rider: uuid.New()}
	contacts := fakeContacts{f.cust: {ID: f.cust, Phone: "+919830012345", Name: "Asha"}, f.rider: {ID: f.rider, Phone: "+919830000101", Name: "Ravi"}}
	f.s = NewService(pool, f.push, f.text, contacts, f.pub, Config{UnsubscribeSecret: []byte("test"), PublicURL: "https://api.test", MaskedNumber: "+911234567890"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return f
}

func (f *fixture) event(t *testing.T, order uuid.UUID, status string, rider bool, extra map[string]any) {
	t.Helper()
	e := map[string]any{"order_id": order, "code": "K7P-2QX", "status": status, "customer_id": f.cust, "restaurant_id": uuid.New(), "at": time.Now()}
	if rider {
		e["rider_id"] = f.rider
	}
	for k, v := range extra {
		e[k] = v
	}
	b, _ := json.Marshal(e)
	topic := TopicOrderStatusChanged
	if status == "placed" {
		topic = TopicOrderPlaced
	}
	if err := f.s.HandleMessage(context.Background(), topic, b); err != nil {
		t.Fatal(err)
	}
}

func TestOrderNotifications(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.cust, Device{Token: "ExponentPushToken[abcdefghijklmnop]", App: "customer", Locale: "bn"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RegisterDevice(ctx, f.cust, Device{Token: "not a token", App: "customer", Locale: "en"}); err == nil {
		t.Fatal("bad token accepted")
	}
	order := uuid.New()
	f.event(t, order, "placed", false, nil)
	f.event(t, order, "accepted", false, nil)
	f.event(t, order, "accepted", false, nil) // replayed
	f.event(t, order, "picked_up", true, nil)
	f.event(t, order, "delivered", true, nil)
	if n := f.push.count(); n != 3 {
		t.Fatalf("pushes %d, want 3", n)
	}
	if got := f.push.sent[0].Title; got != "অর্ডার K7P-2QX গৃহীত" {
		t.Fatalf("Bengali title %q", got)
	}

	// The phone was uninstalled: the token is forgotten, and bad news goes by SMS.
	f.push.gone["ExponentPushToken[abcdefghijklmnop]"] = true
	o2 := uuid.New()
	f.event(t, o2, "placed", false, nil)
	f.event(t, o2, "rejected", false, map[string]any{"refund_paise": 60140, "fault": "restaurant"})
	if len(f.text.sent) != 1 || !strings.Contains(f.text.sent[0], "sms|+919830012345|") || !strings.Contains(f.text.sent[0], "₹601.40") {
		t.Fatalf("sms: %v", f.text.sent)
	}
	devs, _ := f.s.q.DevicesFor(ctx, devicesFor(f.cust, "customer"))
	if len(devs) != 0 {
		t.Fatal("gone token kept")
	}
	// Customers who cancel themselves get nothing.
	o3 := uuid.New()
	f.event(t, o3, "cancelled", false, map[string]any{"fault": "customer"})
	if len(f.text.sent) != 1 {
		t.Fatal("told the customer about their own cancel")
	}

	// Riders get a push for new offers.
	if err := f.s.RegisterDevice(ctx, f.rider, Device{Token: "ExponentPushToken[riderriderrider1]", App: "rider", Locale: "hi"}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"rider_id": f.rider, "order_id": o2, "reason": "offered"})
	_ = f.s.HandleMessage(ctx, TopicOffersChanged, b)
	if f.push.sent[len(f.push.sent)-1].Title != "नई डिलीवरी का अनुरोध" {
		t.Fatalf("rider push: %+v", f.push.sent[len(f.push.sent)-1])
	}
	// History (a new consumer reading old events) doesn't notify anyone.
	before, texts := f.push.count(), len(f.text.sent)
	old := uuid.New()
	f.event(t, old, "rejected", false, map[string]any{"at": time.Now().Add(-3 * time.Hour), "fault": "restaurant"})
	b, _ = json.Marshal(map[string]any{"rider_id": f.rider, "order_id": old, "reason": "offered", "at": time.Now().Add(-time.Hour)})
	_ = f.s.HandleMessage(ctx, TopicOffersChanged, b)
	if f.push.count() != before || len(f.text.sent) != texts {
		t.Fatal("notified about old events")
	}
	log, _ := f.s.Log(ctx, &f.cust, nil)
	if len(log) < 4 {
		t.Fatalf("log has %d messages", len(log))
	}
}

func TestMarketingConsentAndUnsubscribe(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	p := f.s.GetPreferences(ctx, f.cust)
	if !p.OrderPush || p.MarketingSMS || p.ConsentAt != "" {
		t.Fatalf("defaults: %+v", p)
	}
	p.MarketingSMS = true
	p, err := f.s.SavePreferences(ctx, f.cust, p)
	if err != nil || p.ConsentAt == "" {
		t.Fatalf("consent: %+v %v", p, err)
	}
	if n, _ := f.s.AudienceSize(ctx, "sms"); n != 1 {
		t.Fatalf("audience %d", n)
	}
	if _, err := f.s.StartCampaign(ctx, CampaignInput{Name: "x", Channel: "sms", Content: map[string]text{}}, uuid.New()); err == nil {
		t.Fatal("empty campaign accepted")
	}
	c, err := f.s.StartCampaign(ctx, CampaignInput{Name: "Rain offer", Channel: "sms", Content: map[string]text{"en": {Body: "20% off tonight"}}}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		cs, _ := f.s.Campaigns(ctx)
		if len(cs) == 1 && cs[0].Status == "sent" {
			if cs[0].Recipients != 1 || cs[0].ID != c.ID {
				t.Fatalf("campaign: %+v", cs[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("campaign never finished")
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.text.mu.Lock()
	msg := f.text.sent[0]
	f.text.mu.Unlock()
	i := strings.Index(msg, "https://api.test/v1/notify/unsubscribe?")
	if !strings.HasPrefix(msg, "sms|+919830012345|20% off tonight") || i < 0 {
		t.Fatalf("campaign sms: %q", msg)
	}
	link, _ := url.Parse(strings.Fields(msg[i:])[0])
	q := link.Query()
	if err := f.s.Unsubscribe(ctx, f.cust, "sms", "forged"); err == nil {
		t.Fatal("forged link worked")
	}
	if err := f.s.Unsubscribe(ctx, f.cust, q.Get("c"), q.Get("s")); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.s.AudienceSize(ctx, "sms"); n != 0 {
		t.Fatal("still subscribed")
	}
}

func TestChatAndCalls(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cust, rider, admin, stranger := Caller{ID: f.cust}, Caller{ID: f.rider, IsRider: true}, Caller{ID: uuid.New(), IsAdmin: true}, Caller{ID: uuid.New()}
	order := uuid.New()
	thread := "order:" + order.String()
	f.event(t, order, "placed", false, nil)
	if _, err := f.s.PostMessage(ctx, cust, thread, "hello"); !isCode(err, "chat_closed") {
		t.Fatalf("chat before a rider: %v", err)
	}
	if _, err := f.s.StartCall(ctx, cust, order); !isCode(err, "call_unavailable") {
		t.Fatalf("call before a rider: %v", err)
	}
	f.event(t, order, "picked_up", true, nil)
	_ = f.s.RegisterDevice(ctx, f.rider, Device{Token: "ExponentPushToken[riderriderrider1]", App: "rider", Locale: "en"})
	m, err := f.s.PostMessage(ctx, cust, thread, "Ring 98300 12345 please, gate 2")
	if err != nil || m.Body != "Ring [number hidden] please, gate 2" {
		t.Fatalf("customer message: %+v %v", m, err)
	}
	if _, err := f.s.PostMessage(ctx, rider, thread, "Coming up"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReadThread(ctx, stranger, thread, 0); !isCode(err, "forbidden") {
		t.Fatalf("stranger read: %v", err)
	}
	th, err := f.s.ReadThread(ctx, rider, thread, 0)
	if err != nil || len(th.Messages) != 2 || th.Messages[0].Mine || !th.Messages[1].Mine || !th.CanWrite {
		t.Fatalf("rider view: %+v %v", th, err)
	}
	if th, _ := f.s.ReadThread(ctx, admin, thread, th.Messages[0].ID); len(th.Messages) != 1 {
		t.Fatal("after id ignored")
	}
	if f.push.count() != 1 || f.push.sent[0].Title != "Message from the customer" {
		t.Fatalf("rider push: %+v", f.push.sent)
	}
	if len(f.pub.evs) != 2 {
		t.Fatalf("live events %d", len(f.pub.evs))
	}

	call, err := f.s.StartCall(ctx, cust, order)
	if err != nil || call.Callee != "rider" || len(call.PIN) != 4 {
		t.Fatalf("call: %+v %v", call, err)
	}
	if _, err := f.s.StartCall(ctx, stranger, order); !isCode(err, "not_found") {
		t.Fatalf("stranger call: %v", err)
	}

	off := NewService(f.pool, f.push, f.text, fakeContacts{}, nil, Config{UnsubscribeSecret: []byte("x")}, f.s.log)
	if _, err := off.StartCall(ctx, cust, order); !isCode(err, "calls_off") {
		t.Fatalf("call without a number: %v", err)
	}

	// Support: the customer writes, the team sees it waiting and replies.
	sup := "support:" + f.cust.String()
	if _, err := f.s.PostMessage(ctx, cust, "support:me", "Where is my refund?"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.PostMessage(ctx, stranger, sup, "hi"); !isCode(err, "forbidden") {
		t.Fatalf("stranger in support: %v", err)
	}
	in, _ := f.s.SupportInbox(ctx, "open")
	if len(in) != 1 || !in[0].Waiting || in[0].UserRole != "customer" {
		t.Fatalf("inbox: %+v", in)
	}
	if _, err := f.s.PostMessage(ctx, admin, sup, "It reached your bank today."); err != nil {
		t.Fatal(err)
	}
	in, _ = f.s.SupportInbox(ctx, "open")
	if in[0].Waiting {
		t.Fatal("still waiting after the reply")
	}
	if err := f.s.CloseSupport(ctx, sup); err != nil {
		t.Fatal(err)
	}
	if in, _ := f.s.SupportInbox(ctx, "open"); len(in) != 0 {
		t.Fatal("closed thread still open")
	}
}

func isCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// #27: the customer hears how their complaint ended, once.
func TestComplaintNotifications(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.cust, Device{Token: "ExponentPushToken[ticketticketticket]", App: "customer", Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	ticket := map[string]any{"action": "resolved", "ticket_id": uuid.New(), "order_id": uuid.New(), "code": "K7P-2QX",
		"customer_id": f.cust, "refund_paise": 26000, "refund_to": "wallet", "note": "Refunded automatically.", "at": time.Now()}
	b, _ := json.Marshal(ticket)
	for range 2 {
		if err := f.s.HandleMessage(ctx, TopicTicket, b); err != nil {
			t.Fatal(err)
		}
	}
	if f.push.count() != 1 || !strings.Contains(f.push.sent[0].Body, "₹260") || !strings.Contains(f.push.sent[0].Body, "wallet") {
		t.Fatalf("refund push: %+v", f.push.sent)
	}
	// Turned down: the agent's note is the message. Charge waivers are not for customers.
	ticket["ticket_id"], ticket["refund_paise"], ticket["note"] = uuid.New(), 0, "The photo shows the dish as made."
	b, _ = json.Marshal(ticket)
	_ = f.s.HandleMessage(ctx, TopicTicket, b)
	ticket["ticket_id"], ticket["action"] = uuid.New(), "charge_waived"
	b, _ = json.Marshal(ticket)
	_ = f.s.HandleMessage(ctx, TopicTicket, b)
	if f.push.count() != 2 || !strings.Contains(f.push.sent[1].Body, "dish as made") {
		t.Fatalf("closed push: %+v", f.push.sent)
	}
}

// #28: the rider hears about a tip added after delivery, once.
func TestTipNotification(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.rider, Device{Token: "ExponentPushToken[tiptiptiptiptip1]", App: "rider", Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"order_id": uuid.New(), "code": "K7P-2QX", "rider_id": f.rider, "amount_paise": 3000, "method": "wallet", "at": time.Now()})
	for range 2 {
		if err := f.s.HandleMessage(ctx, TopicTip, b); err != nil {
			t.Fatal(err)
		}
	}
	if f.push.count() != 1 || f.push.sent[0].Title != "You got a ₹30 tip" {
		t.Fatalf("tip push: %+v", f.push.sent)
	}
}

// #50: a rider hears once that a booked shift starts soon, and if it is called off.
func TestShiftNotifications(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.rider, Device{Token: "ExponentPushToken[shiftshiftsh1]", App: "rider", Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	from := time.Now().Add(25 * time.Minute)
	ev := map[string]any{"reason": "soon", "ref": uuid.New(), "rider_id": f.rider, "starts_at": from, "ends_at": from.Add(4 * time.Hour)}
	for _, reason := range []string{"soon", "soon", "cancelled"} {
		ev["reason"] = reason
		b, _ := json.Marshal(ev)
		if err := f.s.HandleMessage(ctx, TopicShift, b); err != nil {
			t.Fatal(err)
		}
	}
	if f.push.count() != 2 || f.push.sent[0].Title != "Your shift starts at "+from.In(ist).Format("15:04") || f.push.sent[1].Title != "Your shift was called off" {
		t.Fatalf("shift pushes: %+v", f.push.sent)
	}
}

// #51: a rider hears about a new level once, in their language.
func TestLevelNotifications(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.rider, Device{Token: "ExponentPushToken[levellevell1]", App: "rider", Locale: "bn"}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"rider_id": f.rider, "level": "gold", "up": true, "at": time.Now()})
	for range 2 {
		if err := f.s.HandleMessage(ctx, TopicLevel, b); err != nil {
			t.Fatal(err)
		}
	}
	if f.push.count() != 1 || f.push.sent[0].Title != "আপনি এখন গোল্ড" {
		t.Fatalf("level pushes: %+v", f.push.sent)
	}
}

// #40: membership bought and about to end, each told once in the user's language.
func TestMembershipNotifications(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.s.RegisterDevice(ctx, f.cust, Device{Token: "ExponentPushToken[membermember1]", App: "customer", Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	e := map[string]any{"event": "paid", "kind": "membership", "id": uuid.New(), "customer_id": f.cust, "amount_paise": 14900, "method": "online",
		"name": "Plus", "ends_at": time.Date(2027, 1, 28, 20, 0, 0, 0, time.UTC), "at": time.Now()}
	for _, event := range []string{"paid", "paid", "ending", "refunded", "something_new"} {
		e["event"], e["refund_to"] = event, "wallet"
		b, _ := json.Marshal(e)
		if err := f.s.HandleMessage(ctx, TopicPurchase, b); err != nil {
			t.Fatal(err)
		}
	}
	if f.push.count() != 3 || !strings.Contains(f.push.sent[0].Body, "29/01/2027") || f.push.sent[1].Title != "Plus ends on 29/01/2027" ||
		!strings.Contains(f.push.sent[2].Body, "₹149 is in your wallet") {
		t.Fatalf("pushes: %+v", f.push.sent)
	}
}
