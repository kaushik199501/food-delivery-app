package orders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Membership (#40). A customer buys one period of a plan at a time; nothing
// renews by itself. A renewal bought early starts when the current period
// ends. The plan's terms are copied to the purchase, so an admin's edit never
// changes what somebody paid for.

// TopicPurchase carries money for things that aren't orders: paid, refunded,
// and "ending" as a reminder. The ledger books it and notify tells the customer.
const TopicPurchase = "customer.purchase"

// PurchaseEvent is the payload of TopicPurchase.
//
//	membership  paid, refunded, ending
//	gift_card   paid, refunded, redeemed (customer_id got the money), expired, ending (#42)
//	referral    joined (credit for the new customer), invited (for their friend) (#41)
//	party       (#43) quoted, declined, unanswered, due, cancelled: news only;
//	            deposit, balance: paid; deposit_refunded, balance_refunded;
//	            kept: the restaurant keeps the deposit; started: it became an order
type PurchaseEvent struct {
	Event       string    `json:"event"`
	Kind        string    `json:"kind"`
	ID          uuid.UUID `json:"id"`
	CustomerID  uuid.UUID `json:"customer_id"`
	AmountPaise int64     `json:"amount_paise"`
	Method      string    `json:"method"`              // online or wallet
	RefundTo    string    `json:"refund_to,omitempty"` // source or wallet
	Name        string    `json:"name"`
	// Parties only (#43).
	Code         string     `json:"code,omitempty"`
	RestaurantID *uuid.UUID `json:"restaurant_id,omitempty"`
	EndsAt       *time.Time `json:"ends_at,omitempty"`
	At           time.Time  `json:"at"`
}

func purchaseEvent(ctx context.Context, q *ordersdb.Queries, e PurchaseEvent) error {
	e.At = time.Now()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: TopicPurchase, Key: e.ID.String(), Payload: b})
}

const plansCacheFor = time.Minute

var (
	errPlanGone        = newErr(http.StatusNotFound, "plan_not_found", "this plan is no longer sold")
	errPlanChanged     = newErr(http.StatusConflict, "plan_changed", "this plan's price has changed; please check it again")
	errAlreadyRenewed  = newErr(http.StatusConflict, "already_renewed", "you've already bought your next period")
	errNoMembership    = newErr(http.StatusNotFound, "not_found", "membership not found")
	errNoRefund        = newErr(http.StatusConflict, "not_refundable", "this membership can't be refunded any more; it runs until its last day and won't renew by itself")
	errMembershipOver  = newErr(http.StatusConflict, "membership_ended", "your membership has ended; please check the new total")
	errMembershipFunds = newErr(http.StatusConflict, "wallet_low", "your wallet balance is less than the price; pick another way to pay")
)

// Plan is a membership plan as customers see it.
type Plan struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PricePaise int64     `json:"price_paise"`
	Days       int32     `json:"days"`
	Benefits
	RefundDays int32 `json:"refund_days"`
}

func planOf(p ordersdb.OrdersMemberPlan) Plan {
	return Plan{ID: p.ID, Name: p.Name, PricePaise: p.PricePaise, Days: p.Days, RefundDays: p.RefundDays,
		Benefits: Benefits{FreeDelivery: p.FreeDelivery, FreeDeliveryMinPaise: p.FreeDeliveryMinPaise,
			DiscountBps: int64(p.DiscountBps), DiscountMaxPaise: p.DiscountMaxPaise, DiscountMinPaise: p.DiscountMinPaise}}
}

func benefitsOf(m ordersdb.OrdersMembership) Benefits {
	return Benefits{FreeDelivery: m.FreeDelivery, FreeDeliveryMinPaise: m.FreeDeliveryMinPaise,
		DiscountBps: int64(m.DiscountBps), DiscountMaxPaise: m.DiscountMaxPaise, DiscountMinPaise: m.DiscountMinPaise}
}

type planCache struct {
	mu    sync.Mutex
	at    time.Time
	value []Plan
}

func (s *Service) dropPlans() {
	s.plans.mu.Lock()
	s.plans.value = nil
	s.plans.mu.Unlock()
}

// Plans are the plans on sale, cheapest first, cached a minute.
func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	s.plans.mu.Lock()
	defer s.plans.mu.Unlock()
	if s.plans.value != nil && time.Since(s.plans.at) < plansCacheFor {
		return s.plans.value, nil
	}
	rows, err := s.q.ListLivePlans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Plan, len(rows))
	for i, r := range rows {
		out[i] = planOf(r)
	}
	s.plans.value, s.plans.at = out, time.Now()
	return out, nil
}

// ---------- in the cart ----------

// QuoteMember tells the cart about the customer's running membership.
type QuoteMember struct {
	Name   string    `json:"name"`
	EndsAt time.Time `json:"ends_at"`
	// How much more food makes the delivery free (0 = it is, or it doesn't apply).
	FreeDeliveryGapPaise int64 `json:"free_delivery_gap_paise"`
}

// MemberOffer is the plan that would save most on this cart.
type MemberOffer struct {
	PlanID      uuid.UUID `json:"plan_id"`
	Name        string    `json:"name"`
	PricePaise  int64     `json:"price_paise"`
	Days        int32     `json:"days"`
	SavingPaise int64     `json:"saving_paise"`
}

// quoteMember finds the customer's running membership for a quote and
// returns its benefits (nil when they aren't a member).
func (s *Service) quoteMember(ctx context.Context, customerID uuid.UUID, q *Quote, items int64, pickup bool) (*Benefits, error) {
	live, err := s.q.LivePeriods(ctx, customerID)
	if err != nil || len(live) == 0 || live[0].StartsAt.After(time.Now()) {
		return nil, err
	}
	m := live[0]
	b := benefitsOf(m)
	q.member = &m
	q.Member = &QuoteMember{Name: m.PlanName, EndsAt: *live[len(live)-1].EndsAt}
	if b.FreeDelivery && !pickup {
		q.Member.FreeDeliveryGapPaise = max(b.FreeDeliveryMinPaise-items, 0)
	}
	return &b, nil
}

// memberOffer works out which plan would save this cart the most (nil: none would).
func (s *Service) memberOffer(ctx context.Context, p Pricing, lines []Line, dist int, tip int64, d *Discount, now Bill) (*MemberOffer, error) {
	plans, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	var best *MemberOffer
	for _, pl := range plans {
		b, err := p.Compute(lines, dist, tip, d, &pl.Benefits)
		if err != nil {
			return nil, err
		}
		if saving := now.TotalPaise - b.TotalPaise; saving > 0 && (best == nil || saving > best.SavingPaise) {
			best = &MemberOffer{PlanID: pl.ID, Name: pl.Name, PricePaise: pl.PricePaise, Days: pl.Days, SavingPaise: saving}
		}
	}
	return best, nil
}

// ---------- the customer's membership ----------

// Period is one bought period.
type Period struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PricePaise int64     `json:"price_paise"`
	Method     string    `json:"method"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	Benefits
	Orders     int32 `json:"orders"`
	SavedPaise int64 `json:"saved_paise"`
	// RefundUntil is set while cancelling gives a full refund.
	RefundUntil *time.Time `json:"refund_until,omitempty"`
}

// Membership is what the customer has: the running period and the next one.
type Membership struct {
	Current *Period `json:"current,omitempty"`
	Next    *Period `json:"next,omitempty"`
}

// refundUntil is until when a period can be cancelled for a full refund, nil
// when it can't be. Only an unused period, and only the last one bought.
func refundUntil(m ordersdb.OrdersMembership, orders int32, last bool, now time.Time) *time.Time {
	if !last || orders > 0 {
		return nil
	}
	// The days count from the start, so a renewal bought early isn't worse off.
	from := *m.PaidAt
	if m.StartsAt.After(from) {
		from = *m.StartsAt
	}
	until := from.AddDate(0, 0, int(m.RefundDays))
	if until.After(*m.EndsAt) {
		until = *m.EndsAt
	}
	if !now.Before(until) {
		return nil
	}
	return &until
}

// Membership is the customer's running and next period with their savings.
func (s *Service) Membership(ctx context.Context, customerID uuid.UUID) (*Membership, error) {
	live, err := s.q.LivePeriods(ctx, customerID)
	out := &Membership{}
	if err != nil || len(live) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, len(live))
	for i, m := range live {
		ids[i] = m.ID
	}
	used, err := s.q.MembershipUse(ctx, ids)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for i, m := range live {
		p := &Period{ID: m.ID, Name: m.PlanName, PricePaise: m.PricePaise, Method: m.Method, StartsAt: *m.StartsAt, EndsAt: *m.EndsAt, Benefits: benefitsOf(m)}
		for _, u := range used {
			if u.MembershipID == m.ID {
				p.Orders, p.SavedPaise = u.Orders, u.SavedPaise
			}
		}
		p.RefundUntil = refundUntil(m, p.Orders, i == len(live)-1, now)
		if m.StartsAt.After(now) {
			out.Next = p
		} else {
			out.Current = p
		}
	}
	return out, nil
}

// JoinRequest buys a period.
type JoinRequest struct {
	PlanID uuid.UUID `json:"plan_id"`
	// PricePaise is the price the customer saw; a different one is refused.
	PricePaise     int64  `json:"price_paise"`
	Method         string `json:"method"` // online or wallet
	IdempotencyKey string `json:"idempotency_key"`
	ReturnURL      string `json:"return_url"`
}

// Joined is the answer to a purchase: a page to pay on, or done.
type Joined struct {
	ID          uuid.UUID  `json:"id"`
	Status      string     `json:"status"` // pending, active
	CheckoutURL string     `json:"checkout_url,omitempty"`
	Membership  Membership `json:"membership"`
}

// Join buys a period: the first, or a renewal that follows the current one.
// Repeating it with the same key never buys twice; for an online purchase
// not paid yet it opens a fresh payment.
func (s *Service) Join(ctx context.Context, customerID uuid.UUID, r JoinRequest) (*Joined, error) {
	if r.Method != "online" && r.Method != "wallet" {
		return nil, invalid("method must be online or wallet")
	}
	if k := len(r.IdempotencyKey); k < 8 || k > 64 {
		return nil, invalid("idempotency_key must be 8 to 64 characters")
	}
	var m ordersdb.OrdersMembership
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockCustomer(ctx, customerID); err != nil {
			return err
		}
		var err error
		m, err = q.MembershipByKey(ctx, ordersdb.MembershipByKeyParams{CustomerID: customerID, IdempotencyKey: r.IdempotencyKey})
		if err == nil {
			return nil // a retry
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		plan, err := q.GetMemberPlan(ctx, r.PlanID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !plan.IsActive {
			return errPlanGone
		}
		if err != nil {
			return err
		}
		if plan.PricePaise != r.PricePaise {
			return errPlanChanged
		}
		if live, err := q.LivePeriods(ctx, customerID); err != nil {
			return err
		} else if hasNext(live) {
			return errAlreadyRenewed
		}
		if m, err = q.CreateMembership(ctx, ordersdb.CreateMembershipParams{
			CustomerID: customerID, PlanID: r.PlanID, Method: r.Method, IdempotencyKey: r.IdempotencyKey,
		}); err != nil {
			return err
		}
		if r.Method == "online" {
			return nil
		}
		err = s.pay.BuyFromWallet(ctx, tx, customerID, payments.ForMembership, m.ID, m.PricePaise, m.PlanName)
		if errors.Is(err, payments.ErrWalletLow) {
			return errMembershipFunds
		}
		if err != nil {
			return err
		}
		m, err = s.activate(ctx, q, m)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &Joined{ID: m.ID, Status: m.Status}
	if m.Status == "pending" {
		co, err := s.pay.Start(ctx, payments.ForMembership, m.ID, customerID, m.PricePaise, withParam(r.ReturnURL, "joined", m.ID.String()))
		if errors.Is(err, payments.ErrBadReturn) {
			return nil, invalid("return_url is not an app link we can send people back to")
		}
		if err != nil {
			return nil, err
		}
		out.CheckoutURL = co.URL
	}
	ms, err := s.Membership(ctx, customerID)
	if err != nil {
		return nil, err
	}
	out.Membership = *ms
	return out, nil
}

// withParam adds a query parameter to a return address, so the page the
// customer comes back to knows which purchase to ask about.
func withParam(raw, key, value string) string {
	u, err := url.Parse(raw)
	if raw == "" || err != nil {
		return raw // Start refuses a bad address
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func hasNext(live []ordersdb.OrdersMembership) bool {
	return len(live) > 0 && live[len(live)-1].StartsAt.After(time.Now())
}

// activate starts a paid period, now or when the current one ends. The caller
// holds the customer's lock.
func (s *Service) activate(ctx context.Context, q *ordersdb.Queries, m ordersdb.OrdersMembership) (ordersdb.OrdersMembership, error) {
	live, err := q.LivePeriods(ctx, m.CustomerID)
	if err != nil {
		return m, err
	}
	if hasNext(live) {
		return m, payments.ErrNotWaiting
	}
	start := time.Now()
	if len(live) > 0 {
		start = *live[0].EndsAt
	}
	end := start.AddDate(0, 0, int(m.Days))
	m, err = q.ActivateMembership(ctx, ordersdb.ActivateMembershipParams{ID: m.ID, StartsAt: &start, EndsAt: &end})
	if errors.Is(err, pgx.ErrNoRows) {
		return m, payments.ErrNotWaiting
	}
	if err != nil {
		return m, err
	}
	return m, purchaseEvent(ctx, q, PurchaseEvent{Event: "paid", Kind: payments.ForMembership, ID: m.ID, CustomerID: m.CustomerID,
		AmountPaise: m.PricePaise, Method: m.Method, Name: m.PlanName, EndsAt: m.EndsAt})
}

// PurchasePaid is the gateway confirming an online purchase (payments.Orders).
func (s *Service) PurchasePaid(ctx context.Context, tx pgx.Tx, purpose string, id uuid.UUID, amountPaise int64) error {
	q := s.q.WithTx(tx)
	switch purpose {
	case payments.ForMembership:
	case payments.ForGiftCard:
		return s.giftPaid(ctx, q, id, amountPaise)
	case payments.ForPartyDeposit, payments.ForPartyBalance:
		p, err := q.LockParty(ctx, id)
		if err != nil {
			return err
		}
		_, err = s.partyPaid(ctx, q, p, purpose, amountPaise, "online")
		return err
	default:
		return errors.New("orders: unknown purchase " + purpose)
	}
	m, err := q.GetMembership(ctx, id)
	if err != nil {
		return err
	}
	if m.PricePaise != amountPaise {
		return errors.New("orders: paid amount differs from the membership price")
	}
	if err := q.LockCustomer(ctx, m.CustomerID); err != nil {
		return err
	}
	_, err = s.activate(ctx, q, m)
	return err
}

// CheckMembership asks the gateway about an online purchase, for when the
// customer comes back before the webhook.
func (s *Service) CheckMembership(ctx context.Context, customerID, id uuid.UUID) (*Joined, error) {
	m, err := s.q.GetMembership(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && m.CustomerID != customerID {
		return nil, errNoMembership
	}
	if err != nil {
		return nil, err
	}
	if m.Status == "pending" {
		if err := s.pay.Check(ctx, id); err != nil {
			return nil, err
		}
		if m, err = s.q.GetMembership(ctx, id); err != nil {
			return nil, err
		}
	}
	ms, err := s.Membership(ctx, customerID)
	if err != nil {
		return nil, err
	}
	return &Joined{ID: id, Status: m.Status, Membership: *ms}, nil
}

// CancelMembership ends an unused period with a full refund.
func (s *Service) CancelMembership(ctx context.Context, customerID, id uuid.UUID, refundTo string) (*Membership, error) {
	if refundTo != "" && refundTo != payments.ToSource && refundTo != payments.ToWallet {
		return nil, invalid("refund_to must be source or wallet")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockCustomer(ctx, customerID); err != nil {
			return err
		}
		m, err := q.LockMembership(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (m.CustomerID != customerID || m.Status == "pending") {
			return errNoMembership
		}
		if err != nil {
			return err
		}
		if m.Status == "cancelled" {
			return nil // a repeat
		}
		live, err := q.LivePeriods(ctx, customerID)
		if err != nil {
			return err
		}
		used, err := q.MembershipUse(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		var orders int32
		for _, u := range used {
			orders = u.Orders
		}
		last := len(live) > 0 && live[len(live)-1].ID == id
		if refundUntil(m, orders, last, time.Now()) == nil {
			return errNoRefund
		}
		dest, err := s.pay.RefundPurchase(ctx, tx, payments.ForMembership, id, customerID, m.PricePaise, m.Method, refundTo, "Cancelled "+m.PlanName)
		if err != nil {
			return err
		}
		if _, err := q.CancelMembership(ctx, ordersdb.CancelMembershipParams{ID: id, RefundTo: dest}); err != nil {
			return err
		}
		return purchaseEvent(ctx, q, PurchaseEvent{Event: "refunded", Kind: payments.ForMembership, ID: id, CustomerID: customerID,
			AmountPaise: m.PricePaise, Method: m.Method, RefundTo: dest, Name: m.PlanName})
	})
	if err != nil {
		return nil, err
	}
	s.pay.Kick()
	return s.Membership(ctx, customerID)
}

// RemindEnding tells members whose last period ends within three days, once.
func (s *Service) RemindEnding(ctx context.Context) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		ms, err := q.ClaimEndingMemberships(ctx)
		if err != nil {
			return err
		}
		for _, m := range ms {
			if err := purchaseEvent(ctx, q, PurchaseEvent{Event: "ending", Kind: payments.ForMembership, ID: m.ID, CustomerID: m.CustomerID,
				Name: m.PlanName, EndsAt: m.EndsAt}); err != nil {
				return err
			}
		}
		n = len(ms)
		return nil
	})
	return n, err
}

// RunPurchases reminds members and looks after gift cards every ten minutes until ctx ends.
func (s *Service) RunPurchases(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		if _, err := s.RemindEnding(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: membership reminders", "err", err)
		}
		if err := s.TidyGiftCards(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: gift cards", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ---------- admin ----------

// AdminPlan is a plan as the admin panel shows it.
type AdminPlan struct {
	Plan
	IsActive bool  `json:"is_active"`
	Members  int32 `json:"members"` // customers in a running period
}

// PlanInput is what the admin form sends.
type PlanInput struct {
	Name       string `json:"name"`
	PricePaise int64  `json:"price_paise"`
	Days       int32  `json:"days"`
	Benefits
	RefundDays int32 `json:"refund_days"`
	IsActive   bool  `json:"is_active"`
}

func (in *PlanInput) clean() map[string]string {
	f := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 40 {
		f["name"] = "1 to 40 characters"
	}
	if in.PricePaise < 100 || in.PricePaise > 500000 {
		f["price_paise"] = "between ₹1 and ₹5,000"
	}
	if in.Days < 1 || in.Days > 366 {
		f["days"] = "between 1 and 366 days"
	}
	if in.DiscountBps < 0 || in.DiscountBps > 5000 {
		f["discount_bps"] = "between 0% and 50%"
	}
	if !in.FreeDelivery && in.DiscountBps == 0 {
		f["discount_bps"] = "a plan needs free delivery or a discount"
	}
	if in.DiscountMaxPaise < 0 || in.DiscountMaxPaise > maxCouponPaise {
		f["discount_max_paise"] = "between ₹0 (no cap) and ₹500"
	}
	if in.DiscountMinPaise < 0 || in.DiscountMinPaise > maxCouponMinOrder {
		f["discount_min_paise"] = "between ₹0 and ₹5,000"
	}
	if in.FreeDeliveryMinPaise < 0 || in.FreeDeliveryMinPaise > maxCouponMinOrder {
		f["free_delivery_min_paise"] = "between ₹0 and ₹5,000"
	}
	if in.RefundDays < 0 || in.RefundDays > 30 {
		f["refund_days"] = "between 0 and 30 days"
	}
	if len(f) == 0 {
		return nil
	}
	return f
}

// AdminPlans lists every plan with how many members it has.
func (s *Service) AdminPlans(ctx context.Context) ([]AdminPlan, error) {
	rows, err := s.q.ListMemberPlans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AdminPlan, len(rows))
	for i, r := range rows {
		out[i] = AdminPlan{IsActive: r.IsActive, Members: r.Members, Plan: planOf(ordersdb.OrdersMemberPlan{
			ID: r.ID, Name: r.Name, PricePaise: r.PricePaise, Days: r.Days, FreeDelivery: r.FreeDelivery, FreeDeliveryMinPaise: r.FreeDeliveryMinPaise,
			DiscountBps: r.DiscountBps, DiscountMaxPaise: r.DiscountMaxPaise, DiscountMinPaise: r.DiscountMinPaise, RefundDays: r.RefundDays,
		})}
	}
	return out, nil
}

// SavePlan adds a plan (id nil) or changes one. Existing members keep the terms they bought.
func (s *Service) SavePlan(ctx context.Context, id *uuid.UUID, in PlanInput, by uuid.UUID) (*AdminPlan, error) {
	if f := in.clean(); f != nil {
		return nil, fieldsErr(f)
	}
	var p ordersdb.OrdersMemberPlan
	var err error
	if id == nil {
		p, err = s.q.CreateMemberPlan(ctx, ordersdb.CreateMemberPlanParams{
			Name: in.Name, PricePaise: in.PricePaise, Days: in.Days, FreeDelivery: in.FreeDelivery, FreeDeliveryMinPaise: in.FreeDeliveryMinPaise,
			DiscountBps: int32(in.DiscountBps), DiscountMaxPaise: in.DiscountMaxPaise, DiscountMinPaise: in.DiscountMinPaise,
			RefundDays: in.RefundDays, IsActive: in.IsActive, CreatedBy: uuid.NullUUID{UUID: by, Valid: by != uuid.Nil},
		})
	} else {
		p, err = s.q.UpdateMemberPlan(ctx, ordersdb.UpdateMemberPlanParams{
			ID: *id, Name: in.Name, PricePaise: in.PricePaise, Days: in.Days, FreeDelivery: in.FreeDelivery, FreeDeliveryMinPaise: in.FreeDeliveryMinPaise,
			DiscountBps: int32(in.DiscountBps), DiscountMaxPaise: in.DiscountMaxPaise, DiscountMinPaise: in.DiscountMinPaise,
			RefundDays: in.RefundDays, IsActive: in.IsActive,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, newErr(http.StatusNotFound, "not_found", "plan not found")
		}
	}
	if err != nil {
		return nil, err
	}
	s.dropPlans()
	return &AdminPlan{Plan: planOf(p), IsActive: p.IsActive}, nil
}

// ---------- HTTP ----------

func (h *Handler) membershipRoutes(r chi.Router) {
	r.Get("/v1/membership/plans", func(w http.ResponseWriter, r *http.Request) {
		plans, err := h.svc.Plans(r.Context())
		if err == nil {
			w.Header().Set("Cache-Control", "public, max-age=60")
		}
		h.reply(w, http.StatusOK, map[string]any{"plans": plans}, err)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/membership", func(w http.ResponseWriter, r *http.Request) {
			out, err := h.svc.Membership(r.Context(), customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/membership", func(w http.ResponseWriter, r *http.Request) {
			var in JoinRequest
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.Join(r.Context(), customerID(r), in)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/membership/{id}/check", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			out, err := h.svc.CheckMembership(r.Context(), customerID(r), id)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/membership/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			var in struct {
				RefundTo string `json:"refund_to"`
			}
			if r.ContentLength != 0 && !decode(w, r, &in) {
				return
			}
			out, err := h.svc.CancelMembership(r.Context(), customerID(r), id, in.RefundTo)
			h.reply(w, http.StatusOK, out, err)
		})
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/member-plans", func(w http.ResponseWriter, r *http.Request) {
			plans, err := h.svc.AdminPlans(r.Context())
			h.reply(w, http.StatusOK, map[string]any{"plans": plans}, err)
		})
		r.Post("/v1/admin/member-plans", func(w http.ResponseWriter, r *http.Request) {
			var in PlanInput
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SavePlan(r.Context(), nil, in, customerID(r))
			h.reply(w, http.StatusCreated, out, err)
		})
		r.Put("/v1/admin/member-plans/{id}", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			var in PlanInput
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SavePlan(r.Context(), &id, in, customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
	})
}
