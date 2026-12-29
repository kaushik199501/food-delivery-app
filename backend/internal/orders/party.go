package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Party orders (#43): food for many people on a later day.
//
//	requested  the customer asked; the restaurant answers by reply_by
//	quoted     the restaurant's price; a deposit (or the whole total) takes it
//	confirmed  the deposit is paid and the day is held
//	paid       everything is paid
//	started    the kitchen has it: an ordinary, already accepted order
//
// declined, cancelled and expired are the other ends. Money paid is held
// apart in the ledger until the party starts or ends. No rider is involved:
// the customer collects the food or the restaurant brings it.

// ByRestaurant is the fulfilment of a party the restaurant delivers itself.
const ByRestaurant = "restaurant"

const (
	partyMinGuests = 10
	partyMaxGuests = 2000
	partyMaxQty    = 2000
	partyMaxLines  = 60
	partyMaxPaise  = 50_000_000 // ₹5,00,000
	// partyLead is how long before the event the order reaches the kitchen board.
	partyLead = 3 * time.Hour
	// partyPrep is the cooking time shown on that order.
	partyPrep = 120
	// partyDepositGap: with less time than this before the balance is due,
	// the whole total is paid at once.
	partyDepositGap = 6 * time.Hour
	// partyOpenRequests a customer may have waiting at a time.
	partyOpenRequests = 5
)

// PartyRules are the platform's rules (orders settings row "party"). Dates
// worked out from them are copied to a quote, so changing the rules never
// changes an offer already made.
type PartyRules struct {
	Enabled        bool `json:"enabled"`
	DepositPercent int  `json:"deposit_percent"`
	// FreeCancelHours before the event the customer still gets the deposit back.
	FreeCancelHours int `json:"free_cancel_hours"`
	// BalanceDueHours before the event the rest must be paid.
	BalanceDueHours int `json:"balance_due_hours"`
	// ReplyHours the restaurant has to answer; QuoteHours the customer has to decide.
	ReplyHours   int `json:"reply_hours"`
	QuoteHours   int `json:"quote_hours"`
	MaxAheadDays int `json:"max_ahead_days"`
}

// DefaultPartyRules apply until an admin saves others.
func DefaultPartyRules() PartyRules {
	return PartyRules{Enabled: true, DepositPercent: 25, FreeCancelHours: 48, BalanceDueHours: 24, ReplyHours: 24, QuoteHours: 48, MaxAheadDays: 90}
}

// Validate keeps the rules sensible.
func (r PartyRules) Validate() error {
	switch {
	case r.DepositPercent < 5 || r.DepositPercent > 100:
		return fmt.Errorf("%w: the deposit must be 5%% to 100%%", settings.ErrInvalid)
	case r.BalanceDueHours < 6 || r.BalanceDueHours > 168:
		return fmt.Errorf("%w: the balance must be due 6 to 168 hours before", settings.ErrInvalid)
	case r.FreeCancelHours < r.BalanceDueHours || r.FreeCancelHours > 336:
		return fmt.Errorf("%w: free cancelling must end before the balance is due, at most 336 hours before", settings.ErrInvalid)
	case r.ReplyHours < 1 || r.ReplyHours > 72 || r.QuoteHours < 1 || r.QuoteHours > 168:
		return fmt.Errorf("%w: restaurants get 1 to 72 hours to answer and customers 1 to 168 to decide", settings.ErrInvalid)
	case r.MaxAheadDays < 7 || r.MaxAheadDays > 365:
		return fmt.Errorf("%w: parties can be booked 7 to 365 days ahead", settings.ErrInvalid)
	}
	return nil
}

var (
	errPartyOff      = newErr(http.StatusConflict, "party_off", "this restaurant doesn't take party orders right now")
	errPartySoon     = newErr(http.StatusConflict, "party_too_soon", "the restaurant needs more notice; please pick a later time")
	errPartyFar      = newErr(http.StatusConflict, "party_too_far", "that's too far ahead; please pick an earlier day")
	errPartyFull     = newErr(http.StatusConflict, "party_day_full", "the restaurant is fully booked that day; please pick another")
	errPartyMany     = newErr(http.StatusConflict, "party_too_many", "you already have several party requests waiting for an answer")
	errPartyNotFound = newErr(http.StatusNotFound, "not_found", "party order not found")
	errPartyMoved    = newErr(http.StatusConflict, "party_changed", "this party order has changed; please look at it again")
	errPartyPayAll   = newErr(http.StatusConflict, "party_pay_all", "the party is close, so the whole amount is paid now")
	errPartyFunds    = newErr(http.StatusConflict, "wallet_low", "your wallet balance is less than the amount; pick another way to pay")
	errPartyDelivers = newErr(http.StatusConflict, "party_no_delivery", "this restaurant doesn't deliver party orders; you can collect it")
)

// PartySettings are a restaurant's own terms.
type PartySettings struct {
	Enabled        bool  `json:"enabled"`
	MinNoticeHours int32 `json:"min_notice_hours"`
	MaxPerDay      int32 `json:"max_per_day"`
	MinOrderPaise  int64 `json:"min_order_paise"`
	// Delivers: the restaurant brings the food with its own people.
	Delivers bool `json:"delivers"`
}

// PartyTerms is what a customer needs before asking.
type PartyTerms struct {
	PartySettings
	Rules     PartyRules `json:"rules"`
	MinGuests int        `json:"min_guests"`
}

// PartyTerms are a restaurant's terms; enabled is false when either the
// restaurant or the platform doesn't take party orders.
func (s *Service) PartyTerms(ctx context.Context, restaurantID uuid.UUID) (*PartyTerms, error) {
	st, err := s.partySettings(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	t := &PartyTerms{PartySettings: st, Rules: s.party.Get(ctx), MinGuests: partyMinGuests}
	t.Enabled = t.Enabled && t.Rules.Enabled
	return t, nil
}

func (s *Service) partySettings(ctx context.Context, restaurantID uuid.UUID) (PartySettings, error) {
	r, err := s.q.GetPartySettings(ctx, restaurantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PartySettings{MinNoticeHours: 48, MaxPerDay: 2, MinOrderPaise: 500000}, nil
	}
	return PartySettings{Enabled: r.Enabled, MinNoticeHours: r.MinNoticeHours, MaxPerDay: r.MaxPerDay, MinOrderPaise: r.MinOrderPaise, Delivers: r.Delivers}, err
}

// SetPartySettings saves a restaurant's terms (owners only).
func (s *Service) SetPartySettings(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, in PartySettings) (*PartyTerms, error) {
	if !c.HasScoped(auth.RoleRestaurantOwner, restaurantID) {
		return nil, errPartyNotFound
	}
	f := map[string]string{}
	if in.MinNoticeHours < 12 || in.MinNoticeHours > 336 {
		f["min_notice_hours"] = "12 hours to 14 days"
	}
	if in.MaxPerDay < 1 || in.MaxPerDay > 50 {
		f["max_per_day"] = "1 to 50"
	}
	if in.MinOrderPaise < 0 || in.MinOrderPaise > 10_000_000 {
		f["min_order_paise"] = "₹0 to ₹1,00,000"
	}
	if len(f) > 0 {
		return nil, fieldsErr(f)
	}
	if _, err := s.q.SavePartySettings(ctx, ordersdb.SavePartySettingsParams{RestaurantID: restaurantID, Enabled: in.Enabled,
		MinNoticeHours: in.MinNoticeHours, MaxPerDay: in.MaxPerDay, MinOrderPaise: in.MinOrderPaise, Delivers: in.Delivers}); err != nil {
		return nil, err
	}
	return s.PartyTerms(ctx, restaurantID)
}

// PartyLine is a dish asked for or offered. The restaurant may add lines of
// its own (no item_id), such as "Live phuchka counter".
type PartyLine struct {
	ItemID         *uuid.UUID `json:"item_id,omitempty"`
	Name           string     `json:"name"`
	Options        string     `json:"options"`
	Quantity       int        `json:"quantity"`
	UnitPricePaise int64      `json:"unit_price_paise"`
	IsVeg          bool       `json:"is_veg"`
}

// Party is a party order as the customer, the restaurant or an admin sees it.
type Party struct {
	ID             uuid.UUID   `json:"id"`
	Code           string      `json:"code"`
	Status         string      `json:"status"`
	RestaurantID   uuid.UUID   `json:"restaurant_id"`
	RestaurantName string      `json:"restaurant_name"`
	EventAt        time.Time   `json:"event_at"`
	Guests         int32       `json:"guests"`
	Fulfilment     string      `json:"fulfilment"` // pickup or restaurant
	Address        string      `json:"address,omitempty"`
	DistanceM      int         `json:"distance_m,omitempty"`
	Note           string      `json:"note"`
	Lines          []PartyLine `json:"lines"`
	ReplyBy        time.Time   `json:"reply_by"`
	CreatedAt      time.Time   `json:"created_at"`
	// Quote is the restaurant's latest offer (absent until there is one).
	Quote     *PartyQuote `json:"quote,omitempty"`
	PaidPaise int64       `json:"paid_paise"`
	// Pay says what the customer can pay now (absent when nothing).
	Pay *PartyPay `json:"pay,omitempty"`
	// CancelRefundPaise is what would come back if the customer cancelled now.
	CanCancel         bool       `json:"can_cancel"`
	CancelRefundPaise int64      `json:"cancel_refund_paise"`
	ClosedBy          string     `json:"closed_by,omitempty"`
	CloseReason       string     `json:"close_reason,omitempty"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
	RefundPaise       int64      `json:"refund_paise"`
	OrderID           *uuid.UUID `json:"order_id,omitempty"`
}

// PartyQuote is a restaurant's offer with the bill worked out.
type PartyQuote struct {
	Lines           []PartyLine `json:"lines"`
	Note            string      `json:"note"`
	Bill            Bill        `json:"bill"`
	DepositPaise    int64       `json:"deposit_paise"`
	ExpiresAt       time.Time   `json:"expires_at"`
	BalanceDueAt    time.Time   `json:"balance_due_at"`
	FreeCancelUntil time.Time   `json:"free_cancel_until"`
}

// PartyPay is what the customer can pay now: the deposit (0 when it's too
// close to the party), or everything still owed.
type PartyPay struct {
	DepositPaise int64 `json:"deposit_paise"`
	RestPaise    int64 `json:"rest_paise"`
}

func depositAllowed(p ordersdb.OrdersParty, now time.Time) bool {
	return p.DepositPaise < p.TotalPaise && p.BalanceDueAt != nil && now.Before(p.BalanceDueAt.Add(-partyDepositGap))
}

// partyRefund is what goes back from each payment when a party ends. The
// deposit is kept when the customer ends it after the free time, or never
// pays the rest.
func partyRefund(p ordersdb.OrdersParty, by string, now time.Time) (deposit, balance, kept int64) {
	if p.DepositPaidPaise == 0 {
		return 0, 0, 0
	}
	if (by == ActorCustomer || by == "unpaid") && !now.Before(*p.FreeCancelUntil) {
		kept = p.DepositPaise
	}
	return p.DepositPaidPaise - kept, p.BalancePaidPaise, kept
}

func partyView(p ordersdb.OrdersParty, actor string) (Party, error) {
	now := time.Now()
	v := Party{ID: p.ID, Code: p.Code, Status: p.Status, RestaurantID: p.RestaurantID, RestaurantName: p.RestaurantName, EventAt: p.EventAt,
		Guests: p.Guests, Fulfilment: p.Fulfilment, Address: p.Address, Note: p.Note, Lines: []PartyLine{}, ReplyBy: p.ReplyBy, CreatedAt: p.CreatedAt,
		PaidPaise: p.DepositPaidPaise + p.BalancePaidPaise, ClosedBy: p.ClosedBy, CloseReason: p.CloseReason, ClosedAt: p.ClosedAt, RefundPaise: p.RefundPaise}
	if p.Fulfilment == ByRestaurant {
		v.DistanceM = DistanceM(p.RestaurantLat, p.RestaurantLng, p.Lat, p.Lng)
	}
	if err := json.Unmarshal(p.Lines, &v.Lines); err != nil {
		return v, err
	}
	if p.OrderID.Valid {
		v.OrderID = &p.OrderID.UUID
	}
	if p.QuotedAt != nil {
		q := PartyQuote{Lines: []PartyLine{}, Note: p.QuoteNote, DepositPaise: p.DepositPaise, ExpiresAt: *p.QuoteExpiresAt,
			BalanceDueAt: *p.BalanceDueAt, FreeCancelUntil: *p.FreeCancelUntil}
		if err := errors.Join(json.Unmarshal(p.QuoteLines, &q.Lines), json.Unmarshal(p.Bill, &q.Bill)); err != nil {
			return v, err
		}
		v.Quote = &q
	}
	if actor != ActorCustomer {
		return v, nil
	}
	switch p.Status {
	case "quoted":
		v.CanCancel = true
		if now.Before(*p.QuoteExpiresAt) {
			v.Pay = &PartyPay{RestPaise: p.TotalPaise}
			if depositAllowed(p, now) {
				v.Pay.DepositPaise = p.DepositPaise
			}
		}
	case "confirmed":
		v.Pay = &PartyPay{RestPaise: p.TotalPaise - p.DepositPaidPaise}
	}
	if slices.Contains([]string{"requested", "confirmed", "paid"}, p.Status) {
		v.CanCancel = true
		d, b, _ := partyRefund(p, ActorCustomer, now)
		v.CancelRefundPaise = d + b
	}
	return v, nil
}

func partyViews(rows []ordersdb.OrdersParty, actor string) ([]Party, error) {
	out := make([]Party, len(rows))
	for i, r := range rows {
		v, err := partyView(r, actor)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// partyEvent tells the ledger and notify what happened to a party.
func partyEvent(ctx context.Context, q *ordersdb.Queries, event string, p ordersdb.OrdersParty, paise int64, method, refundTo string, ends *time.Time) error {
	return purchaseEvent(ctx, q, PurchaseEvent{Event: event, Kind: "party", ID: p.ID, CustomerID: p.CustomerID, AmountPaise: paise,
		Method: method, RefundTo: refundTo, Name: p.RestaurantName, Code: p.Code, RestaurantID: &p.RestaurantID, EndsAt: ends})
}

// PartyRequest asks a restaurant for a price.
type PartyRequest struct {
	RestaurantID   uuid.UUID  `json:"restaurant_id"`
	EventAt        time.Time  `json:"event_at"`
	Guests         int32      `json:"guests"`
	Fulfilment     string     `json:"fulfilment"`
	Address        *Address   `json:"address,omitempty"`
	Lines          []PartyAsk `json:"lines"`
	Note           string     `json:"note"`
	IdempotencyKey string     `json:"idempotency_key"`
}

// PartyAsk is one dish from the menu. Add-ons go in the note.
type PartyAsk struct {
	ItemID    uuid.UUID  `json:"item_id"`
	VariantID *uuid.UUID `json:"variant_id,omitempty"`
	Quantity  int        `json:"quantity"`
}

func (r *PartyRequest) clean() error {
	r.Note = strings.TrimSpace(r.Note)
	f := map[string]string{}
	if r.Guests < partyMinGuests || r.Guests > partyMaxGuests {
		f["guests"] = "from 10 to 2,000 people"
	}
	if r.EventAt.IsZero() || !r.EventAt.Truncate(SlotLength).Equal(r.EventAt) {
		f["event_at"] = "on the hour or half hour"
	}
	switch r.Fulfilment {
	case Pickup:
		r.Address = nil
	case ByRestaurant:
		if r.Address == nil || strings.TrimSpace(r.Address.Text) == "" || utf8.RuneCountInString(r.Address.Text) > 300 ||
			r.Address.Lat < -90 || r.Address.Lat > 90 || r.Address.Lng < -180 || r.Address.Lng > 180 {
			f["address"] = "where should the food go?"
		}
	default:
		f["fulfilment"] = "pickup or restaurant"
	}
	if len(r.Lines) == 0 && utf8.RuneCountInString(r.Note) < 10 {
		f["lines"] = "pick some dishes, or describe what you'd like"
	}
	if len(r.Lines) > partyMaxLines {
		f["lines"] = "up to 60 dishes"
	}
	for _, l := range r.Lines {
		if l.Quantity < 1 || l.Quantity > partyMaxQty {
			f["lines"] = "each dish needs a number from 1 to 2,000"
		}
	}
	if utf8.RuneCountInString(r.Note) > 1000 {
		f["note"] = "up to 1,000 characters"
	}
	if k := len(r.IdempotencyKey); k < 8 || k > 64 {
		f["idempotency_key"] = "8 to 64 characters"
	}
	if len(f) > 0 {
		return fieldsErr(f)
	}
	return nil
}

// partyDay is the event's calendar day in India.
func partyDay(at time.Time) (from, to time.Time) {
	y, m, d := at.In(kolkata).Date()
	from = time.Date(y, m, d, 0, 0, 0, 0, kolkata)
	return from, from.AddDate(0, 0, 1)
}

func dayFull(ctx context.Context, q *ordersdb.Queries, restaurantID uuid.UUID, at time.Time, most int32) (bool, error) {
	from, to := partyDay(at)
	n, err := q.PartiesBooked(ctx, ordersdb.PartiesBookedParams{RestaurantID: restaurantID, Day: from, NextDay: to})
	return n >= most, err
}

// earliest is the smaller of two times.
func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// partyCutoff is when it's too late to agree on a party: half the notice
// the restaurant asks for.
func partyCutoff(eventAt time.Time, noticeHours int32) time.Time {
	return eventAt.Add(-time.Duration(noticeHours) * time.Hour / 2)
}

// AskParty sends a request to a restaurant.
func (s *Service) AskParty(ctx context.Context, customer uuid.UUID, r PartyRequest) (*Party, error) {
	if err := r.clean(); err != nil {
		return nil, err
	}
	if p, err := s.q.PartyByKey(ctx, ordersdb.PartyByKeyParams{CustomerID: customer, IdempotencyKey: r.IdempotencyKey}); err == nil {
		v, err := partyView(p, ActorCustomer)
		return &v, err
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	t, err := s.PartyTerms(ctx, r.RestaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	switch {
	case !t.Enabled:
		return nil, errPartyOff
	case r.Fulfilment == ByRestaurant && !t.Delivers:
		return nil, errPartyDelivers
	case r.EventAt.Before(now.Add(time.Duration(t.MinNoticeHours) * time.Hour)):
		return nil, errPartySoon
	case r.EventAt.After(now.AddDate(0, 0, t.Rules.MaxAheadDays)):
		return nil, errPartyFar
	}
	if full, err := dayFull(ctx, s.q, r.RestaurantID, r.EventAt, t.MaxPerDay); err != nil {
		return nil, err
	} else if full {
		return nil, errPartyFull
	}
	asked := make([]CartLine, len(r.Lines))
	for i, l := range r.Lines {
		asked[i] = CartLine{ItemID: l.ItemID, VariantID: l.VariantID, Quantity: l.Quantity}
	}
	pc, err := s.catalog.PriceCheck(ctx, r.RestaurantID, asked, Destination{Pickup: true})
	if errors.Is(err, ErrRestaurantNotFound) {
		return nil, errRestaurantGone
	}
	if err != nil {
		return nil, err
	}
	if len(pc.Lines) != len(asked) {
		return nil, fmt.Errorf("catalog priced %d of %d lines", len(pc.Lines), len(asked))
	}
	lines := make([]PartyLine, len(asked))
	var worth int64
	for i, l := range pc.Lines {
		worth += l.UnitPricePaise * int64(asked[i].Quantity)
		// Sold out today, or missing add-ons, doesn't matter for a later day.
		if l.Name == "" {
			return nil, errItemUnavailable
		}
		lines[i] = PartyLine{ItemID: &l.ItemID, Name: l.Name, Options: l.Options, Quantity: asked[i].Quantity, UnitPricePaise: l.UnitPricePaise, IsVeg: l.IsVeg}
	}
	// With a note there may be more to it than the dishes; the restaurant decides.
	if worth < t.MinOrderPaise && r.Note == "" {
		return nil, newErr(http.StatusConflict, "party_too_small", "this restaurant takes party orders from "+fmt.Sprintf("₹%d", t.MinOrderPaise/100)+" of food")
	}
	b, err := json.Marshal(lines)
	if err != nil {
		return nil, err
	}
	code, err := randomString(codeAlphabet, 6)
	if err != nil {
		return nil, err
	}
	in := ordersdb.CreatePartyParams{Code: code[:3] + "-" + code[3:], CustomerID: customer, RestaurantID: r.RestaurantID, RestaurantName: pc.Restaurant.Name,
		RestaurantLat: pc.Restaurant.Lat, RestaurantLng: pc.Restaurant.Lng, EventAt: r.EventAt, Guests: r.Guests, Fulfilment: r.Fulfilment, Note: r.Note,
		Lines: b, IdempotencyKey: r.IdempotencyKey,
		ReplyBy: earliest(now.Add(time.Duration(t.Rules.ReplyHours)*time.Hour), partyCutoff(r.EventAt, t.MinNoticeHours))}
	if r.Address != nil {
		in.Address, in.Lat, in.Lng = strings.TrimSpace(r.Address.Text), r.Address.Lat, r.Address.Lng
	}
	var p ordersdb.OrdersParty
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockCustomer(ctx, customer); err != nil {
			return err
		}
		open, err := q.OpenPartyRequests(ctx, customer)
		if err != nil {
			return err
		}
		if open >= partyOpenRequests {
			return errPartyMany
		}
		p, err = q.CreateParty(ctx, in)
		if errors.Is(err, pgx.ErrNoRows) { // a double press got here first
			p, err = q.PartyByKey(ctx, ordersdb.PartyByKeyParams{CustomerID: customer, IdempotencyKey: r.IdempotencyKey})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	v, err := partyView(p, ActorCustomer)
	return &v, err
}

// Parties are a customer's party orders, newest first.
func (s *Service) Parties(ctx context.Context, customer uuid.UUID) ([]Party, error) {
	rows, err := s.q.CustomerParties(ctx, customer)
	if err != nil {
		return nil, err
	}
	return partyViews(rows, ActorCustomer)
}

// MyParty is one of the customer's party orders.
func (s *Service) MyParty(ctx context.Context, customer, id uuid.UUID) (*Party, error) {
	p, err := s.q.GetParty(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && p.CustomerID != customer {
		return nil, errPartyNotFound
	}
	if err != nil {
		return nil, err
	}
	v, err := partyView(p, ActorCustomer)
	return &v, err
}

// changeParty locks a party, checks who is asking, and changes it.
func (s *Service) changeParty(ctx context.Context, id uuid.UUID, actor string, mayAct func(ordersdb.OrdersParty) bool,
	change func(tx pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error)) (*Party, error) {
	var p ordersdb.OrdersParty
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		p, err = q.LockParty(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !mayAct(p) {
			return errPartyNotFound
		}
		if err != nil {
			return err
		}
		p, err = change(tx, q, p)
		return err
	})
	if err != nil {
		return nil, err
	}
	v, err := partyView(p, actor)
	return &v, err
}

func ownedBy(customer uuid.UUID) func(ordersdb.OrdersParty) bool {
	return func(p ordersdb.OrdersParty) bool { return p.CustomerID == customer }
}

func cookedBy(c *auth.Claims) func(ordersdb.OrdersParty) bool {
	return func(p ordersdb.OrdersParty) bool { return canActForRestaurant(c, p.RestaurantID) }
}

// PartyAnswer is what the restaurant offers.
type PartyAnswer struct {
	Lines []PartyLine `json:"lines"`
	Note  string      `json:"note"`
}

func (a *PartyAnswer) clean() (int64, error) {
	a.Note = strings.TrimSpace(a.Note)
	f := map[string]string{}
	if len(a.Lines) == 0 || len(a.Lines) > partyMaxLines {
		f["lines"] = "1 to 60 lines"
	}
	var total int64
	for i := range a.Lines {
		l := &a.Lines[i]
		l.Name, l.Options = strings.TrimSpace(l.Name), strings.TrimSpace(l.Options)
		if n := utf8.RuneCountInString(l.Name); n < 1 || n > 120 || utf8.RuneCountInString(l.Options) > 200 {
			f["lines"] = "every line needs a name"
		} else if l.Quantity < 1 || l.Quantity > partyMaxQty || l.UnitPricePaise < 1 || l.UnitPricePaise > partyMaxPaise {
			f["lines"] = "every line needs a number and a price"
		} else {
			total += int64(l.Quantity) * l.UnitPricePaise
		}
	}
	if total > partyMaxPaise {
		f["lines"] = "a party order can come to ₹5,00,000 at most"
	}
	if utf8.RuneCountInString(a.Note) > 500 {
		f["note"] = "up to 500 characters"
	}
	if len(f) > 0 {
		return 0, fieldsErr(f)
	}
	return total, nil
}

// QuoteParty sends or changes the restaurant's price, until the customer pays.
func (s *Service) QuoteParty(ctx context.Context, c *auth.Claims, id uuid.UUID, a PartyAnswer) (*Party, error) {
	if _, err := a.clean(); err != nil {
		return nil, err
	}
	rules := s.party.Get(ctx)
	lines := make([]Line, len(a.Lines))
	for i, l := range a.Lines {
		lines[i] = Line{UnitPricePaise: l.UnitPricePaise, Quantity: l.Quantity}
	}
	bill, err := s.pricing.Get(ctx).forPickup().Compute(lines, 0, 0, nil, nil)
	if err != nil {
		return nil, err
	}
	lb, err := json.Marshal(a.Lines)
	if err != nil {
		return nil, err
	}
	bb, err := json.Marshal(bill)
	if err != nil {
		return nil, err
	}
	return s.changeParty(ctx, id, ActorRestaurant, cookedBy(c), func(_ pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error) {
		if p.Status != "requested" && p.Status != "quoted" {
			return p, errPartyMoved
		}
		st, err := s.partySettings(ctx, p.RestaurantID)
		if err != nil {
			return p, err
		}
		now := time.Now()
		cutoff := partyCutoff(p.EventAt, st.MinNoticeHours)
		if !now.Before(cutoff) {
			return p, errPartySoon
		}
		// Whole rupees, so the split is easy to read.
		deposit := min(bill.TotalPaise, (bill.TotalPaise*int64(rules.DepositPercent)/100+99)/100*100)
		p, err = q.QuoteParty(ctx, ordersdb.QuotePartyParams{ID: id, QuoteLines: lb, QuoteNote: a.Note, Bill: bb, TotalPaise: bill.TotalPaise, DepositPaise: deposit,
			QuoteExpiresAt:  ptr(earliest(now.Add(time.Duration(rules.QuoteHours)*time.Hour), cutoff)),
			BalanceDueAt:    ptr(p.EventAt.Add(-time.Duration(rules.BalanceDueHours) * time.Hour)),
			FreeCancelUntil: ptr(p.EventAt.Add(-time.Duration(rules.FreeCancelHours) * time.Hour))})
		if err != nil {
			return p, err
		}
		return p, partyEvent(ctx, q, "quoted", p, p.TotalPaise, "", "", p.QuoteExpiresAt)
	})
}

// AskPartyChange sends a quote back with a wish ("could it be 60 people?").
func (s *Service) AskPartyChange(ctx context.Context, customer, id uuid.UUID, note string, guests int32) (*Party, error) {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 3 || n > 500 {
		return nil, fieldsErr(map[string]string{"note": "say what should change (3 to 500 characters)"})
	}
	if guests != 0 && (guests < partyMinGuests || guests > partyMaxGuests) {
		return nil, fieldsErr(map[string]string{"guests": "from 10 to 2,000 people"})
	}
	return s.changeParty(ctx, id, ActorCustomer, ownedBy(customer), func(_ pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error) {
		if p.Status != "quoted" {
			return p, errPartyMoved
		}
		if guests == 0 {
			guests = p.Guests
		}
		if p.Note != "" {
			note = p.Note + "\n\n" + note
		}
		if r := []rune(note); len(r) > 3000 {
			note = string(r[len(r)-3000:])
		}
		reply := earliest(time.Now().Add(time.Duration(s.party.Get(ctx).ReplyHours)*time.Hour), p.EventAt.Add(-6*time.Hour))
		return q.PartyChangeAsked(ctx, ordersdb.PartyChangeAskedParams{ID: id, Note: note, Guests: guests, ReplyBy: reply})
	})
}

// DeclineParty is the restaurant saying no before anything is paid.
func (s *Service) DeclineParty(ctx context.Context, c *auth.Claims, id uuid.UUID, reason string) (*Party, error) {
	reason, err := partyReason(reason)
	if err != nil {
		return nil, err
	}
	return s.changeParty(ctx, id, ActorRestaurant, cookedBy(c), func(_ pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error) {
		if p.Status == "declined" {
			return p, nil
		}
		if p.Status != "requested" && p.Status != "quoted" {
			return p, errPartyMoved
		}
		p, err := q.CloseParty(ctx, ordersdb.ClosePartyParams{ID: id, Status: "declined", ClosedBy: ActorRestaurant, CloseReason: reason})
		if err != nil {
			return p, err
		}
		return p, partyEvent(ctx, q, "declined", p, 0, "", "", nil)
	})
}

func partyReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > 300 {
		return "", fieldsErr(map[string]string{"reason": "say why (3 to 300 characters)"})
	}
	return reason, nil
}

// PartyPayment starts paying for a party.
type PartyPayment struct {
	// Part is "deposit", or "rest" for everything still owed.
	Part      string `json:"part"`
	Method    string `json:"method"` // online or wallet
	ReturnURL string `json:"return_url"`
}

// PartyPaying is the answer: a page to pay on, or the party as it is now.
type PartyPaying struct {
	CheckoutURL string `json:"checkout_url,omitempty"`
	Party       Party  `json:"party"`
}

// PayParty pays the deposit or what is still owed, from the wallet at once or
// online. Opening a second payment page is harmless: only one is taken, and
// the other money goes back.
func (s *Service) PayParty(ctx context.Context, customer, id uuid.UUID, in PartyPayment) (*PartyPaying, error) {
	if in.Part != "deposit" && in.Part != "rest" {
		return nil, invalid("part must be deposit or rest")
	}
	if in.Method != "online" && in.Method != "wallet" {
		return nil, invalid("method must be online or wallet")
	}
	var amount int64
	var purpose string
	v, err := s.changeParty(ctx, id, ActorCustomer, ownedBy(customer), func(tx pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error) {
		now := time.Now()
		switch {
		case p.Status == "quoted" && !now.Before(*p.QuoteExpiresAt):
			return p, errPartyMoved
		case p.Status == "quoted" && in.Part == "deposit":
			if !depositAllowed(p, now) {
				return p, errPartyPayAll
			}
			purpose, amount = payments.ForPartyDeposit, p.DepositPaise
		case p.Status == "quoted":
			purpose, amount = payments.ForPartyDeposit, p.TotalPaise
		case p.Status == "confirmed" && in.Part == "rest":
			purpose, amount = payments.ForPartyBalance, p.TotalPaise-p.DepositPaidPaise
		default:
			return p, errPartyMoved
		}
		if purpose == payments.ForPartyDeposit {
			st, err := s.partySettings(ctx, p.RestaurantID)
			if err != nil {
				return p, err
			}
			if full, err := dayFull(ctx, q, p.RestaurantID, p.EventAt, st.MaxPerDay); err != nil {
				return p, err
			} else if full {
				return p, errPartyFull
			}
		}
		if in.Method == "online" {
			return p, nil
		}
		err := s.pay.BuyFromWallet(ctx, tx, customer, purpose, id, amount, "Party order "+p.Code)
		if errors.Is(err, payments.ErrWalletLow) {
			return p, errPartyFunds
		}
		if err != nil {
			return p, err
		}
		p, err = s.partyPaid(ctx, q, p, purpose, amount, "wallet")
		if errors.Is(err, payments.ErrNotWaiting) {
			return p, errPartyFull // the last place went a moment ago
		}
		return p, err
	})
	if err != nil {
		return nil, err
	}
	out := &PartyPaying{Party: *v}
	if in.Method == "online" {
		co, err := s.pay.Start(ctx, purpose, id, customer, amount, withParam(in.ReturnURL, "paid", "1"))
		if errors.Is(err, payments.ErrBadReturn) {
			return nil, invalid("return_url is not an app link we can send people back to")
		}
		if err != nil {
			return nil, err
		}
		out.CheckoutURL = co.URL
	}
	return out, nil
}

// partyPaid records money that arrived for a locked party. ErrNotWaiting
// means it can't be used, so it goes back.
func (s *Service) partyPaid(ctx context.Context, q *ordersdb.Queries, p ordersdb.OrdersParty, purpose string, paise int64, method string) (ordersdb.OrdersParty, error) {
	if purpose == payments.ForPartyBalance {
		if p.Status != "confirmed" || paise != p.TotalPaise-p.DepositPaidPaise {
			return p, payments.ErrNotWaiting
		}
		p, err := q.PartyBalancePaid(ctx, ordersdb.PartyBalancePaidParams{ID: p.ID, Method: method, Paise: paise})
		if err != nil {
			return p, err
		}
		return p, partyEvent(ctx, q, "balance", p, paise, method, "", &p.EventAt)
	}
	// The price may have changed while they were paying the old one.
	if p.Status != "quoted" || (paise != p.DepositPaise && paise != p.TotalPaise) {
		return p, payments.ErrNotWaiting
	}
	if err := q.LockCustomer(ctx, p.RestaurantID); err != nil { // one booking at a time per restaurant
		return p, err
	}
	st, err := s.partySettings(ctx, p.RestaurantID)
	if err != nil {
		return p, err
	}
	if full, err := dayFull(ctx, q, p.RestaurantID, p.EventAt, st.MaxPerDay); err != nil {
		return p, err
	} else if full {
		return p, payments.ErrNotWaiting
	}
	p, err = q.PartyDepositPaid(ctx, ordersdb.PartyDepositPaidParams{ID: p.ID, Method: method, Paise: paise})
	if err != nil {
		return p, err
	}
	return p, partyEvent(ctx, q, "deposit", p, paise, method, "", &p.EventAt)
}

// CheckParty asks the gateway about a party's payments, for when the
// customer comes back before the webhook.
func (s *Service) CheckParty(ctx context.Context, customer, id uuid.UUID) (*Party, error) {
	if _, err := s.MyParty(ctx, customer, id); err != nil {
		return nil, err
	}
	if err := s.pay.Check(ctx, id); err != nil {
		return nil, err
	}
	return s.MyParty(ctx, customer, id)
}

// endParty closes a party that may have money in it, and sends the money
// where it belongs.
func (s *Service) endParty(ctx context.Context, tx pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty, by, reason, to string) (ordersdb.OrdersParty, error) {
	if to == "" {
		to = payments.ToSource
	}
	deposit, balance, kept := partyRefund(p, by, time.Now())
	p, err := q.CloseParty(ctx, ordersdb.ClosePartyParams{ID: p.ID, Status: "cancelled", ClosedBy: by, CloseReason: reason, RefundPaise: deposit + balance})
	if err != nil {
		return p, err
	}
	for _, r := range []struct {
		purpose, event, method string
		paise                  int64
	}{{payments.ForPartyDeposit, "deposit_refunded", p.DepositMethod, deposit}, {payments.ForPartyBalance, "balance_refunded", p.BalanceMethod, balance}} {
		if r.paise == 0 {
			continue
		}
		dest, err := s.pay.RefundPurchase(ctx, tx, r.purpose, p.ID, p.CustomerID, r.paise, r.method, to, "Party order "+p.Code)
		if err != nil {
			return p, err
		}
		if err := partyEvent(ctx, q, r.event, p, r.paise, r.method, dest, nil); err != nil {
			return p, err
		}
	}
	if kept > 0 {
		if err := partyEvent(ctx, q, "kept", p, kept, "", "", nil); err != nil {
			return p, err
		}
	}
	if by != ActorCustomer {
		return p, partyEvent(ctx, q, "cancelled", p, deposit+balance, "", "", nil)
	}
	return p, nil
}

func (s *Service) cancelParty(ctx context.Context, id uuid.UUID, by string, mayAct func(ordersdb.OrdersParty) bool, reason, to string) (*Party, error) {
	if to != "" && to != payments.ToSource && to != payments.ToWallet {
		return nil, invalid("refund_to must be source or wallet")
	}
	v, err := s.changeParty(ctx, id, by, mayAct, func(tx pgx.Tx, q *ordersdb.Queries, p ordersdb.OrdersParty) (ordersdb.OrdersParty, error) {
		switch p.Status {
		case "cancelled":
			return p, nil // a repeat
		case "requested", "quoted", "confirmed", "paid":
			return s.endParty(ctx, tx, q, p, by, reason, to)
		}
		return p, errPartyMoved
	})
	if err == nil {
		s.pay.Kick()
	}
	return v, err
}

// CancelMyParty is the customer calling it off.
func (s *Service) CancelMyParty(ctx context.Context, customer, id uuid.UUID, to string) (*Party, error) {
	return s.cancelParty(ctx, id, ActorCustomer, ownedBy(customer), "", to)
}

// CancelRestaurantParty is the restaurant calling off a booked party: the
// customer gets everything back.
func (s *Service) CancelRestaurantParty(ctx context.Context, c *auth.Claims, id uuid.UUID, reason string) (*Party, error) {
	reason, err := partyReason(reason)
	if err != nil {
		return nil, err
	}
	return s.cancelParty(ctx, id, ActorRestaurant, func(p ordersdb.OrdersParty) bool { return c.HasScoped(auth.RoleRestaurantOwner, p.RestaurantID) }, reason, "")
}

// AdminCancelParty is support calling it off, with everything back to the customer.
func (s *Service) AdminCancelParty(ctx context.Context, id uuid.UUID, reason string) (*Party, error) {
	reason, err := partyReason(reason)
	if err != nil {
		return nil, err
	}
	return s.cancelParty(ctx, id, ActorAdmin, func(ordersdb.OrdersParty) bool { return true }, reason, "")
}

// RestaurantParties are a restaurant's open party orders by date, or the past ones.
func (s *Service) RestaurantParties(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, past bool) ([]Party, error) {
	if !canActForRestaurant(c, restaurantID) {
		return nil, errPartyNotFound
	}
	list := s.q.OpenRestaurantParties
	if past {
		list = s.q.PastRestaurantParties
	}
	rows, err := list(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	return partyViews(rows, ActorRestaurant)
}

// startParty turns a paid party into an accepted order on the kitchen's board.
func (s *Service) startParty(ctx context.Context, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		p, err := q.LockParty(ctx, id)
		if err != nil || p.Status != "paid" {
			return err // cancelled a moment ago
		}
		var lines []PartyLine
		var bill Bill
		if err := errors.Join(json.Unmarshal(p.QuoteLines, &lines), json.Unmarshal(p.Bill, &bill)); err != nil {
			return err
		}
		otp, err := randomString("0123456789", 4)
		if err != nil {
			return err
		}
		o := ordersdb.InsertOrderParams{
			Status: StatusPlaced, Code: p.Code, CustomerID: p.CustomerID, RestaurantID: p.RestaurantID, RestaurantName: p.RestaurantName,
			RestaurantLat: p.RestaurantLat, RestaurantLng: p.RestaurantLng,
			ItemsTotalPaise: bill.ItemsTotalPaise, PlatformFeePaise: bill.PlatformFeePaise, TaxPaise: bill.TaxPaise, FoodTaxPaise: bill.FoodTaxPaise, TotalPaise: bill.TotalPaise,
			// Already paid and held for the party, so a refund goes to the wallet.
			PaymentMethod: "wallet", DeliveryAddress: p.Address, DeliveryLat: p.Lat, DeliveryLng: p.Lng, DeliveryNote: p.Note,
			DeliveryOtp: otp, PickupOtp: otp, IdempotencyKey: "party-" + id.String(), EtaMinutes: partyPrep,
			Fulfilment: p.Fulfilment, ScheduledFor: &p.EventAt, ReleaseAt: ptr(time.Now()), PartyID: uuid.NullUUID{UUID: id, Valid: true},
		}
		if p.Fulfilment == Pickup {
			o.DeliveryAddress, o.DeliveryLat, o.DeliveryLng = "Pickup at the counter", p.RestaurantLat, p.RestaurantLng
		}
		orderID, err := q.InsertOrder(ctx, o)
		if err != nil {
			return err
		}
		items := make([]ordersdb.InsertOrderItemsParams, len(lines))
		for i, l := range lines {
			items[i] = ordersdb.InsertOrderItemsParams{OrderID: orderID, LineNo: int32(i + 1), Name: l.Name, UnitPricePaise: l.UnitPricePaise,
				Quantity: int32(l.Quantity), IsVeg: l.IsVeg, Options: l.Options, AddonIds: []uuid.UUID{}}
			if l.ItemID != nil {
				items[i].ItemID = *l.ItemID
			}
		}
		if _, err := q.InsertOrderItems(ctx, items); err != nil {
			return err
		}
		if err := q.UpdateOrderStatus(ctx, ordersdb.UpdateOrderStatusParams{ID: orderID, Status: StatusAccepted,
			PaymentStatus: pgtype.Text{String: "paid", Valid: true}, PrepTimeMinutes: pgtype.Int4{Int32: partyPrep, Valid: true}}); err != nil {
			return err
		}
		if err := q.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{OrderID: orderID, ToStatus: StatusAccepted, ActorRole: ActorSystem,
			Note: "party order"}); err != nil {
			return err
		}
		if err := q.StartParty(ctx, ordersdb.StartPartyParams{ID: id, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}}); err != nil {
			return err
		}
		if err := partyEvent(ctx, q, "started", p, p.TotalPaise, "", "", &p.EventAt); err != nil {
			return err
		}
		updated, err := q.GetOrder(ctx, orderID)
		if err != nil {
			return err
		}
		return outbox(ctx, q, TopicOrderStatusChanged, updated)
	})
}

// TidyParties moves parties along with the clock: unanswered requests and
// quotes expire, balances are reminded and then given up on, and paid
// parties reach the kitchen.
func (s *Service) TidyParties(ctx context.Context) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		over, err := q.ExpireParties(ctx)
		if err != nil {
			return err
		}
		for _, p := range over {
			if p.QuotedAt == nil { // they were waiting for an answer that never came
				if err := partyEvent(ctx, q, "unanswered", p, 0, "", "", nil); err != nil {
					return err
				}
			}
		}
		due, err := q.RemindPartyBalances(ctx)
		if err != nil {
			return err
		}
		for _, p := range due {
			if err := partyEvent(ctx, q, "due", p, p.TotalPaise-p.DepositPaidPaise, "", "", p.BalanceDueAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err := s.q.DueParties(ctx, time.Now().Add(partyLead))
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Status == "paid" {
			err = errors.Join(err, s.startParty(ctx, r.ID))
			continue
		}
		// A payment whose webhook got lost still counts.
		if e := s.pay.Check(ctx, r.ID); e != nil {
			s.log.Warn("orders: gateway check before ending a party", "err", e)
			continue // ask again next time rather than keep a deposit wrongly
		}
		err = errors.Join(err, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			p, err := q.LockParty(ctx, r.ID)
			if err != nil || p.Status != "confirmed" {
				return err
			}
			_, err = s.endParty(ctx, tx, q, p, "unpaid", "the rest wasn't paid in time", "")
			return err
		}))
	}
	return err
}

// RunParties calls TidyParties every minute until ctx ends.
func (s *Service) RunParties(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := s.TidyParties(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("orders: party orders", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ---------- admin ----------

// AdminParties is a page of party orders.
type AdminParties struct {
	Rules   PartyRules `json:"rules"`
	Parties []Party    `json:"parties"`
	HasMore bool       `json:"has_more"`
}

// AdminParties lists party orders, newest first.
func (s *Service) AdminParties(ctx context.Context, status string, page httpx.Page) (*AdminParties, error) {
	if status != "" && !slices.Contains([]string{"requested", "quoted", "confirmed", "paid", "started", "declined", "cancelled", "expired"}, status) {
		return nil, invalid("unknown status")
	}
	rows, err := s.q.AdminParties(ctx, ordersdb.AdminPartiesParams{Status: pgtype.Text{String: status, Valid: status != ""},
		Lim: int32(page.Limit + 1), Off: int32(page.Offset)})
	if err != nil {
		return nil, err
	}
	out := &AdminParties{Rules: s.party.Get(ctx)}
	rows, out.HasMore = httpx.Trim(rows, page)
	out.Parties, err = partyViews(rows, ActorAdmin)
	return out, err
}

// SetPartyRules saves the platform's rules; quotes already sent keep theirs.
func (s *Service) SetPartyRules(ctx context.Context, r PartyRules, by uuid.UUID) (PartyRules, error) {
	err := s.party.Put(ctx, r, by)
	if errors.Is(err, settings.ErrInvalid) {
		return r, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	return r, err
}
