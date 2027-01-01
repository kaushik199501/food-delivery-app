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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/imgx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Support (#27): a customer reports a problem with an order. Item problems
// within the rules are refunded at once (to the wallet unless they ask for
// the original payment); everything else waits for a person in the admin
// support desk. When the restaurant was at fault its payout is charged, and
// it can accept or dispute that from its dashboard.

// TopicTicket carries resolved complaints and waived charges (ledger books
// the money, notify tells the customer).
const TopicTicket = "order.ticket"

// Issues a customer can report.
const (
	IssueMissing      = "missing_items"
	IssueWrong        = "wrong_items"
	IssueDamaged      = "damaged"
	IssueQuality      = "quality"
	IssueNotDelivered = "not_delivered"
	IssuePayment      = "payment"
	IssueOther        = "other"
)

var (
	itemIssues  = []string{IssueMissing, IssueWrong, IssueDamaged, IssueQuality}
	autoIssues  = []string{IssueMissing, IssueWrong, IssueDamaged}
	photoIssues = []string{IssueWrong, IssueDamaged, IssueQuality}
	allIssues   = []string{IssueMissing, IssueWrong, IssueDamaged, IssueQuality, IssueNotDelivered, IssuePayment, IssueOther}
	faults      = []string{"restaurant", "rider", "platform", "customer", "none"}
)

const (
	maxTicketPhotos = 3
	ticketPhotoSide = 1600
)

// SupportRules are the admin's settings for complaints (orders settings row "support").
type SupportRules struct {
	// ComplainHours after delivery during which food problems can be reported.
	ComplainHours int `json:"complain_hours"`
	// AutoRefund turns automatic refunds on. They apply to missing, wrong and
	// damaged items, up to AutoRefundMaxPaise, within the monthly refund
	// limits (safeguards), with a photo for wrong or damaged food.
	AutoRefund         bool  `json:"auto_refund"`
	AutoRefundMaxPaise int64 `json:"auto_refund_max_paise"`
	// RestaurantChargePct of a refund for the restaurant's mistake comes off its payout.
	RestaurantChargePct int `json:"restaurant_charge_pct"`
	// ReplyHours: how long support aims to take on complaints that need a person (shown to customers).
	ReplyHours int `json:"reply_hours"`
}

// DefaultSupportRules are the built-in rules.
func DefaultSupportRules() SupportRules {
	return SupportRules{ComplainHours: 48, AutoRefund: true, AutoRefundMaxPaise: 30000, RestaurantChargePct: 100, ReplyHours: 2}
}

// Validate keeps the rules sensible.
func (r SupportRules) Validate() error {
	switch {
	case r.ComplainHours < 1 || r.ComplainHours > 168:
		return fmt.Errorf("%w: complaints can be made for 1 to 168 hours after delivery", settings.ErrInvalid)
	case r.AutoRefundMaxPaise < 0 || r.AutoRefundMaxPaise > 500000:
		return fmt.Errorf("%w: the automatic refund limit must be ₹0 to ₹5,000", settings.ErrInvalid)
	case r.RestaurantChargePct < 0 || r.RestaurantChargePct > 100:
		return fmt.Errorf("%w: the restaurant's share must be 0 to 100%%", settings.ErrInvalid)
	case r.ReplyHours < 1 || r.ReplyHours > 72:
		return fmt.Errorf("%w: reply time must be 1 to 72 hours", settings.ErrInvalid)
	}
	return nil
}

var (
	errTicketExists   = newErr(http.StatusConflict, "already_reported", "you've already reported a problem with this order; our team will reply in Help")
	errTooLate        = newErr(http.StatusConflict, "too_late", "it's too late to report a problem with the food on this order; chat with us instead")
	errBadIssue       = newErr(http.StatusBadRequest, "invalid_request", "this problem can't be reported for this order")
	errNeedItems      = newErr(http.StatusBadRequest, "pick_items", "pick the items that had the problem")
	errNeedPhoto      = newErr(http.StatusBadRequest, "photo_needed", "add a photo of the food so we can sort this out quickly")
	errBadTicketPhoto = newErr(http.StatusBadRequest, "bad_photo", "photos must be JPEG or PNG pictures of up to 10 MB")
	errTicketNotFound = newErr(http.StatusNotFound, "not_found", "complaint not found")
	errTicketClosed   = newErr(http.StatusConflict, "already_resolved", "this complaint has already been decided")
	errNoAnswerNeeded = newErr(http.StatusConflict, "no_answer_needed", "there's nothing to answer on this complaint")
)

// SetBlobs gives the service its private file store (complaint photos).
func (s *Service) SetBlobs(store blob.Store) { s.blobs = store }

// SupportRules are the complaint rules in force now.
func (s *Service) SupportRules(ctx context.Context) SupportRules { return s.support.Get(ctx) }

// SetSupportRules saves new rules from an admin.
func (s *Service) SetSupportRules(ctx context.Context, r SupportRules, by uuid.UUID) (SupportRules, error) {
	if err := s.support.Put(ctx, r, by); err != nil {
		if errors.Is(err, settings.ErrInvalid) {
			return r, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return r, err
	}
	return r, nil
}

// ---------- views ----------

// TicketItem is one order line in a complaint.
type TicketItem struct {
	LineNo         int32  `json:"line_no"`
	Name           string `json:"name"`
	Quantity       int32  `json:"quantity"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

// Ticket is a complaint as its viewer may see it.
type Ticket struct {
	ID                    uuid.UUID    `json:"id"`
	OrderID               uuid.UUID    `json:"order_id"`
	OrderCode             string       `json:"order_code"`
	RestaurantID          uuid.UUID    `json:"restaurant_id"`
	CustomerID            *uuid.UUID   `json:"customer_id,omitempty"` // staff only
	Issue                 string       `json:"issue"`
	Items                 []TicketItem `json:"items"`
	ClaimedPaise          int64        `json:"claimed_paise"`
	Note                  string       `json:"note"`
	Photos                int          `json:"photos"`
	Status                string       `json:"status"`
	Auto                  bool         `json:"auto"`
	EscalatedReason       string       `json:"escalated_reason,omitempty"` // staff only
	RefundPaise           int64        `json:"refund_paise"`
	RefundTo              string       `json:"refund_to,omitempty"`
	Fault                 string       `json:"fault,omitempty"`
	RestaurantChargePaise int64        `json:"restaurant_charge_paise"`
	RestaurantStatus      string       `json:"restaurant_status"`
	RestaurantNote        string       `json:"restaurant_note,omitempty"`
	ResolutionNote        string       `json:"resolution_note,omitempty"`
	ReplyBy               *time.Time   `json:"reply_by,omitempty"` // when support aims to answer an open one
	CreatedAt             time.Time    `json:"created_at"`
	ResolvedAt            *time.Time   `json:"resolved_at,omitempty"`
	// Admin detail only: the customer's refunds this month.
	RefundUse *RefundUse `json:"refund_use,omitempty"`
}

type claimedLine struct {
	LineNo   int32 `json:"line_no"`
	Quantity int32 `json:"quantity"`
}

// ticketViews builds views for a page of tickets with one query for all
// their order lines.
func (s *Service) ticketViews(ctx context.Context, ts []ordersdb.OrdersTicket, actor string) ([]Ticket, error) {
	ids := make([]uuid.UUID, len(ts))
	for i, t := range ts {
		ids[i] = t.OrderID
	}
	lines := map[uuid.UUID]map[int32]ordersdb.OrdersOrderItem{}
	if len(ids) > 0 {
		items, err := s.q.ListItemsForOrders(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if lines[it.OrderID] == nil {
				lines[it.OrderID] = map[int32]ordersdb.OrdersOrderItem{}
			}
			lines[it.OrderID][it.LineNo] = it
		}
	}
	reply := time.Duration(s.SupportRules(ctx).ReplyHours) * time.Hour
	out := make([]Ticket, len(ts))
	for i, t := range ts {
		v := Ticket{
			ID: t.ID, OrderID: t.OrderID, OrderCode: t.OrderCode, RestaurantID: t.RestaurantID, Issue: t.Issue, Items: []TicketItem{},
			ClaimedPaise: t.ClaimedPaise, Note: t.Note, Photos: len(t.Photos), Status: t.Status, Auto: t.Auto, RefundPaise: t.RefundPaise,
			RefundTo: t.RefundTo, Fault: t.Fault, RestaurantChargePaise: t.RestaurantChargePaise, RestaurantStatus: t.RestaurantStatus,
			RestaurantNote: t.RestaurantNote, ResolutionNote: t.ResolutionNote, CreatedAt: t.CreatedAt, ResolvedAt: t.ResolvedAt,
		}
		var claimed []claimedLine
		_ = json.Unmarshal(t.Items, &claimed)
		for _, c := range claimed {
			it := lines[t.OrderID][c.LineNo]
			v.Items = append(v.Items, TicketItem{LineNo: c.LineNo, Name: it.Name, Quantity: c.Quantity, UnitPricePaise: it.UnitPricePaise})
		}
		if t.Status == "open" {
			by := t.CreatedAt.Add(reply)
			v.ReplyBy = &by
		}
		switch actor {
		case ActorAdmin:
			cid := t.CustomerID
			v.CustomerID, v.EscalatedReason = &cid, t.EscalatedReason
		case ActorRestaurant:
			v.RefundTo = ""
		}
		out[i] = v
	}
	return out, nil
}

func (s *Service) ticketView(ctx context.Context, t ordersdb.OrdersTicket, actor string) (*Ticket, error) {
	vs, err := s.ticketViews(ctx, []ordersdb.OrdersTicket{t}, actor)
	if err != nil {
		return nil, err
	}
	return &vs[0], nil
}

func (s *Service) loadTicket(ctx context.Context, c *auth.Claims, id uuid.UUID) (ordersdb.OrdersTicket, string, error) {
	t, err := s.q.GetTicket(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, "", errTicketNotFound
	}
	if err != nil {
		return t, "", err
	}
	actor := actorFor(c)
	uid, _ := c.UserID()
	ok := false
	switch actor {
	case ActorCustomer:
		ok = t.CustomerID == uid
	case ActorRestaurant:
		ok = c.Manages(t.RestaurantID)
	case ActorAdmin:
		ok = true
	}
	if !ok {
		return t, "", errTicketNotFound
	}
	return t, actor, nil
}

// GetTicket returns one complaint to its customer, restaurant or staff.
func (s *Service) GetTicket(ctx context.Context, c *auth.Claims, id uuid.UUID) (*Ticket, error) {
	t, actor, err := s.loadTicket(ctx, c, id)
	if err != nil {
		return nil, err
	}
	v, err := s.ticketView(ctx, t, actor)
	if err != nil {
		return nil, err
	}
	if actor == ActorAdmin {
		u, err := s.RefundUse(ctx, t.CustomerID)
		if err != nil {
			return nil, err
		}
		v.RefundUse = &u
	}
	return v, nil
}

// TicketPhoto returns the nth photo of a complaint (JPEG).
func (s *Service) TicketPhoto(ctx context.Context, c *auth.Claims, id uuid.UUID, n int) ([]byte, error) {
	t, _, err := s.loadTicket(ctx, c, id)
	if err != nil {
		return nil, err
	}
	if n < 0 || n >= len(t.Photos) || s.blobs == nil {
		return nil, errTicketNotFound
	}
	return s.blobs.Get(ctx, t.Photos[n])
}

// ---------- the customer's side ----------

// Help is what the help screen offers for one order.
type Help struct {
	Issues        []string   `json:"issues"`
	ComplainUntil *time.Time `json:"complain_until,omitempty"`
	PhotoIssues   []string   `json:"photo_issues"`
	ReplyHours    int        `json:"reply_hours"`
	Ticket        *Ticket    `json:"ticket,omitempty"`
}

// issuesFor lists what can be reported on an order now.
func issuesFor(o ordersdb.OrdersOrder, r SupportRules, now time.Time) ([]string, *time.Time) {
	switch o.Status {
	case StatusDelivered:
		if o.DeliveredAt != nil {
			until := o.DeliveredAt.Add(time.Duration(r.ComplainHours) * time.Hour)
			if now.Before(until) {
				return allIssues, &until
			}
		}
		return []string{IssuePayment, IssueOther}, nil
	case StatusAwaitingPayment:
		return []string{IssuePayment}, nil
	default:
		// Cancelled, rejected, or still on its way: money questions and anything else.
		return []string{IssuePayment, IssueOther}, nil
	}
}

// HelpFor tells the customer's help screen what it can offer for an order.
func (s *Service) HelpFor(ctx context.Context, customerID, orderID uuid.UUID) (*Help, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.CustomerID != customerID) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	r := s.SupportRules(ctx)
	issues, until := issuesFor(o, r, time.Now())
	h := &Help{Issues: issues, ComplainUntil: until, PhotoIssues: photoIssues, ReplyHours: r.ReplyHours}
	if t, err := s.q.GetTicketForOrder(ctx, orderID); err == nil {
		if h.Ticket, err = s.ticketView(ctx, t, ActorCustomer); err != nil {
			return nil, err
		}
		h.Issues = []string{}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return h, nil
}

// TicketInput is a customer's report.
type TicketInput struct {
	Issue    string        `json:"issue"`
	Items    []claimedLine `json:"items"`
	Note     string        `json:"note"`
	RefundTo string        `json:"refund_to"` // wallet (default, instant) or source
}

// claimValue is what the chosen lines cost the customer, after their share of
// the food discount (free delivery takes nothing off the food).
func claimValue(o ordersdb.OrdersOrder, items []ordersdb.OrdersOrderItem, claim []claimedLine) (int64, error) {
	byLine := map[int32]ordersdb.OrdersOrderItem{}
	for _, it := range items {
		byLine[it.LineNo] = it
	}
	seen := map[int32]bool{}
	var sum int64
	for _, c := range claim {
		it, ok := byLine[c.LineNo]
		if !ok || seen[c.LineNo] || c.Quantity < 1 || c.Quantity > it.Quantity {
			return 0, invalid("pick items from this order, no more than you ordered")
		}
		seen[c.LineNo] = true
		sum += it.UnitPricePaise * int64(c.Quantity)
	}
	if o.ItemsTotalPaise <= 0 {
		return 0, nil
	}
	paid := o.ItemsTotalPaise - (o.DiscountPaise - o.DeliveryDiscountPaise)
	if paid < 0 {
		paid = 0
	}
	return (sum*paid + o.ItemsTotalPaise/2) / o.ItemsTotalPaise, nil
}

// OpenTicket records a complaint and, when the rules allow, refunds it at once.
func (s *Service) OpenTicket(ctx context.Context, customerID, orderID uuid.UUID, in TicketInput, photos [][]byte) (*Ticket, error) {
	o, err := s.q.GetOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.CustomerID != customerID) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	rules := s.SupportRules(ctx)
	allowed, _ := issuesFor(o, rules, time.Now())
	if !slices.Contains(allIssues, in.Issue) {
		return nil, errBadIssue
	}
	if !slices.Contains(allowed, in.Issue) {
		if o.Status == StatusDelivered {
			return nil, errTooLate
		}
		return nil, errBadIssue
	}
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 1000 {
		return nil, invalid("write up to 1000 characters")
	}
	if in.RefundTo != "" && in.RefundTo != payments.ToWallet && in.RefundTo != payments.ToSource {
		return nil, invalid("refund_to must be wallet or source")
	}
	if len(photos) > maxTicketPhotos {
		return nil, invalid(fmt.Sprintf("add up to %d photos", maxTicketPhotos))
	}
	var claimed int64
	switch {
	case slices.Contains(itemIssues, in.Issue):
		if len(in.Items) == 0 {
			return nil, errNeedItems
		}
		items, err := s.q.ListItemsForOrders(ctx, []uuid.UUID{orderID})
		if err != nil {
			return nil, err
		}
		if claimed, err = claimValue(o, items, in.Items); err != nil {
			return nil, err
		}
	case in.Issue == IssueNotDelivered:
		in.Items, claimed = nil, o.TotalPaise
	default:
		in.Items = nil
		if in.Note == "" {
			return nil, invalid("tell us what went wrong")
		}
	}
	if slices.Contains(photoIssues, in.Issue) && len(photos) == 0 {
		return nil, errNeedPhoto
	}

	// Photos are re-encoded (drops location data) and stored before the
	// transaction; a failed complaint leaves at most a few orphan files.
	keys := make([]string, 0, len(photos))
	for _, p := range photos {
		small, err := imgx.Shrink(p, ticketPhotoSide)
		if errors.Is(err, imgx.ErrBad) {
			return nil, errBadTicketPhoto
		}
		if err != nil {
			return nil, err
		}
		if s.blobs == nil {
			return nil, errors.New("orders: no file store for complaint photos")
		}
		key := fmt.Sprintf("tickets/%s/%s.jpg", orderID, uuid.NewString())
		if err := s.blobs.Put(ctx, key, "image/jpeg", small); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}

	// Automatic refund, or why a person must decide.
	use, err := s.RefundUse(ctx, customerID)
	if err != nil {
		return nil, err
	}
	flagged, err := s.needsPerson(ctx, customerID)
	if err != nil {
		return nil, err
	}
	paid := o.PaymentStatus == "paid"
	reason := ""
	switch {
	case !slices.Contains(autoIssues, in.Issue):
		reason = "needs a person: " + strings.ReplaceAll(in.Issue, "_", " ")
	case flagged != "":
		reason = flagged
	case !rules.AutoRefund:
		reason = "automatic refunds are off"
	case !paid:
		reason = "order not paid"
	case claimed <= 0:
		reason = "nothing to refund"
	case claimed > rules.AutoRefundMaxPaise:
		reason = fmt.Sprintf("over the automatic limit (₹%d)", rules.AutoRefundMaxPaise/100)
	case !use.AllowsAutoRefund(claimed):
		reason = fmt.Sprintf("monthly refund limit reached (%d refunds, ₹%d this month)", use.Count, use.Paise/100)
	}
	itemsJSON, _ := json.Marshal(in.Items)
	if in.Items == nil {
		itemsJSON = []byte("[]")
	}
	rider := o.RiderID

	var t ordersdb.OrdersTicket
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		t, err = q.CreateTicket(ctx, ordersdb.CreateTicketParams{
			OrderID: orderID, OrderCode: o.Code, CustomerID: customerID, RestaurantID: o.RestaurantID, RiderID: rider,
			Issue: in.Issue, Items: itemsJSON, ClaimedPaise: claimed, Note: in.Note, Photos: keys, EscalatedReason: reason,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errTicketExists
		}
		if err != nil {
			return err
		}
		if reason != "" {
			return nil
		}
		t, err = s.resolve(ctx, q, tx, t, o, resolution{refund: claimed, refundTo: in.RefundTo, fault: "restaurant", auto: true,
			note: "Refunded automatically."}, rules)
		return err
	})
	if err != nil {
		return nil, err
	}
	if reason == "" {
		s.pay.Kick()
	}
	return s.ticketView(ctx, t, ActorCustomer)
}

// ---------- deciding ----------

type resolution struct {
	refund   int64
	refundTo string
	fault    string
	note     string
	auto     bool
	agent    uuid.NullUUID
}

// resolve refunds (if any), records the decision and tells the ledger and
// the customer, inside the caller's transaction.
func (s *Service) resolve(ctx context.Context, q *ordersdb.Queries, tx pgx.Tx, t ordersdb.OrdersTicket, o ordersdb.OrdersOrder, r resolution, rules SupportRules) (ordersdb.OrdersTicket, error) {
	dest := ""
	if r.refund > 0 {
		var err error
		dest, err = s.pay.Refund(ctx, tx, payments.RefundRequest{
			Support: true, OrderID: o.ID, CustomerID: o.CustomerID, Code: o.Code, AmountPaise: r.refund,
			Method: o.PaymentMethod, Destination: r.refundTo, Reason: "complaint: " + t.Issue,
		})
		if err != nil {
			return t, err
		}
	}
	charge, rstatus := int64(0), "none"
	if r.fault == "restaurant" && r.refund > 0 {
		food := o.ItemsTotalPaise - o.RestaurantDiscountPaise
		charge = min(r.refund, food) * int64(rules.RestaurantChargePct) / 100
		if charge > 0 {
			rstatus = "pending"
		}
	}
	status := "resolved"
	if r.refund == 0 && (r.fault == "customer" || r.fault == "none") {
		status = "rejected"
	}
	out, err := q.ResolveTicket(ctx, ordersdb.ResolveTicketParams{
		ID: t.ID, Status: status, Auto: r.auto, RefundPaise: r.refund, RefundTo: dest, Fault: r.fault,
		RestaurantChargePaise: charge, RestaurantStatus: rstatus, ResolutionNote: r.note, AgentID: r.agent,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errTicketClosed
	}
	if err != nil {
		return t, err
	}
	return out, ticketOutbox(ctx, q, "resolved", out, o)
}

// TicketEvent is published on TopicTicket.
type TicketEvent struct {
	Action                string     `json:"action"` // resolved, charge_waived
	TicketID              uuid.UUID  `json:"ticket_id"`
	OrderID               uuid.UUID  `json:"order_id"`
	Code                  string     `json:"code"`
	CustomerID            uuid.UUID  `json:"customer_id"`
	RestaurantID          uuid.UUID  `json:"restaurant_id"`
	Status                string     `json:"status"` // resolved or rejected
	Issue                 string     `json:"issue"`
	RefundPaise           int64      `json:"refund_paise"`
	RefundTo              string     `json:"refund_to"`
	Fault                 string     `json:"fault"`
	RestaurantChargePaise int64      `json:"restaurant_charge_paise"`
	PaymentMethod         string     `json:"payment_method"`
	Note                  string     `json:"note"`
	Auto                  bool       `json:"auto"`
	At                    time.Time  `json:"at"`
	RiderID               *uuid.UUID `json:"rider_id,omitempty"`
}

func ticketOutbox(ctx context.Context, q *ordersdb.Queries, action string, t ordersdb.OrdersTicket, o ordersdb.OrdersOrder) error {
	e := TicketEvent{
		Action: action, TicketID: t.ID, OrderID: t.OrderID, Code: t.OrderCode, CustomerID: t.CustomerID, RestaurantID: t.RestaurantID,
		Status: t.Status, Issue: t.Issue, RefundPaise: t.RefundPaise, RefundTo: t.RefundTo, Fault: t.Fault,
		RestaurantChargePaise: t.RestaurantChargePaise, PaymentMethod: o.PaymentMethod, Note: t.ResolutionNote, Auto: t.Auto, At: t.UpdatedAt,
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: TopicTicket, Key: t.OrderID.String(), Payload: b})
}

// Decision is an agent's answer to a complaint.
type Decision struct {
	RefundPaise int64  `json:"refund_paise"`
	RefundTo    string `json:"refund_to"` // wallet or source
	Fault       string `json:"fault"`     // restaurant, rider, platform, customer, none
	Note        string `json:"note"`      // shown to the customer
}

// DecideTicket is a support agent refunding (any amount up to what was paid)
// or turning a complaint down. Agents see the monthly refund count but are
// not bound by it.
func (s *Service) DecideTicket(ctx context.Context, agent, id uuid.UUID, d Decision) (*Ticket, error) {
	d.Note = strings.TrimSpace(d.Note)
	switch {
	case !slices.Contains(faults, d.Fault):
		return nil, invalid("say whose fault it was: restaurant, rider, platform, customer or none")
	case d.Note == "" || len([]rune(d.Note)) > 500:
		return nil, invalid("write a short note for the customer (up to 500 characters)")
	case d.RefundPaise < 0:
		return nil, invalid("refund can't be negative")
	case d.RefundTo != "" && d.RefundTo != payments.ToWallet && d.RefundTo != payments.ToSource:
		return nil, invalid("refund_to must be wallet or source")
	}
	rules := s.SupportRules(ctx)
	var t ordersdb.OrdersTicket
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		t, err = q.LockTicket(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errTicketNotFound
		}
		if err != nil {
			return err
		}
		if t.Status != "open" {
			return errTicketClosed
		}
		o, err := q.GetOrderForUpdate(ctx, t.OrderID)
		if err != nil {
			return err
		}
		// Never more than the customer paid, less what a cancel already gave back.
		limit := o.TotalPaise - o.RefundPaise
		if o.PaymentStatus != "paid" && o.PaymentStatus != "refunded" {
			limit = 0
		}
		if d.RefundPaise > limit {
			return invalid(fmt.Sprintf("refund can be at most ₹%.2f (what was paid)", float64(limit)/100))
		}
		t, err = s.resolve(ctx, q, tx, t, o, resolution{refund: d.RefundPaise, refundTo: d.RefundTo, fault: d.Fault, note: d.Note,
			agent: uuid.NullUUID{UUID: agent, Valid: true}}, rules)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.pay.Kick()
	return s.ticketView(ctx, t, ActorAdmin)
}

// ---------- the restaurant's side ----------

// RestaurantTickets lists complaints about a restaurant's orders.
func (s *Service) RestaurantTickets(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, limit, offset int32) ([]Ticket, int, error) {
	if !c.Manages(restaurantID) {
		return nil, 0, errForbidden
	}
	ts, err := s.q.RestaurantTickets(ctx, ordersdb.RestaurantTicketsParams{RestaurantID: restaurantID, MaxRows: limit, Skip: offset})
	if err != nil {
		return nil, 0, err
	}
	pending, err := s.q.CountPendingRestaurantTickets(ctx, restaurantID)
	if err != nil {
		return nil, 0, err
	}
	vs, err := s.ticketViews(ctx, ts, ActorRestaurant)
	return vs, int(pending), err
}

// RespondToTicket is the restaurant accepting a charge or disputing it.
func (s *Service) RespondToTicket(ctx context.Context, c *auth.Claims, id uuid.UUID, accept bool, note string) (*Ticket, error) {
	t, actor, err := s.loadTicket(ctx, c, id)
	if err != nil {
		return nil, err
	}
	if actor != ActorRestaurant {
		return nil, errForbidden
	}
	note = strings.TrimSpace(note)
	to := "accepted"
	if !accept {
		to = "disputed"
		if note == "" || len([]rune(note)) > 500 {
			return nil, invalid("tell us why you disagree (up to 500 characters)")
		}
	}
	t, err = s.q.SetTicketRestaurantStatus(ctx, ordersdb.SetTicketRestaurantStatusParams{ID: t.ID, ToStatus: to, Note: note, FromStatus: "pending"})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoAnswerNeeded
	}
	if err != nil {
		return nil, err
	}
	return s.ticketView(ctx, t, ActorRestaurant)
}

// SettleDispute is support deciding a restaurant's dispute: waive gives the
// charge back on its next payout, otherwise the charge stands.
func (s *Service) SettleDispute(ctx context.Context, id uuid.UUID, waive bool, note string) (*Ticket, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 500 {
		return nil, invalid("write up to 500 characters")
	}
	to := "upheld"
	if waive {
		to = "waived"
	}
	var t ordersdb.OrdersTicket
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		t, err = q.SetTicketRestaurantStatus(ctx, ordersdb.SetTicketRestaurantStatusParams{ID: id, ToStatus: to, Note: "", FromStatus: "disputed"})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoAnswerNeeded
		}
		if err != nil || !waive {
			return err
		}
		o, err := q.GetOrder(ctx, t.OrderID)
		if err != nil {
			return err
		}
		t.ResolutionNote = note
		return ticketOutbox(ctx, q, "charge_waived", t, o)
	})
	if err != nil {
		return nil, err
	}
	return s.ticketView(ctx, t, ActorAdmin)
}

// AdminTickets lists complaints for the support desk: "open" (the queue,
// oldest first), "disputed" (restaurants disagreeing), or "all" (newest first).
func (s *Service) AdminTickets(ctx context.Context, view string, limit, offset int32) ([]Ticket, error) {
	var ts []ordersdb.OrdersTicket
	var err error
	switch view {
	case "", "open":
		ts, err = s.q.OpenTickets(ctx, ordersdb.OpenTicketsParams{MaxRows: limit, Skip: offset})
	case "disputed":
		ts, err = s.q.DisputedTickets(ctx, ordersdb.DisputedTicketsParams{MaxRows: limit, Skip: offset})
	case "all":
		ts, err = s.q.RecentTickets(ctx, ordersdb.RecentTicketsParams{MaxRows: limit, Skip: offset})
	default:
		return nil, invalid("view must be open, disputed or all")
	}
	if err != nil {
		return nil, err
	}
	return s.ticketViews(ctx, ts, ActorAdmin)
}
