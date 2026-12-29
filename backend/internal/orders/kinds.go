package orders

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/phone"
)

// Orders for a later slot (#35), collected at the counter (#36) or sent to
// someone else (#37).

// How an order reaches the customer.
const (
	Delivery = "delivery"
	Pickup   = "pickup"
)

const (
	// SlotLength is how long a chosen slot lasts.
	SlotLength = 30 * time.Minute
	// maxAhead is how far ahead a slot can be. The catalog lists today and
	// the next two days; this is only the outer limit.
	maxAhead = 72 * time.Hour
	// acceptBuffer gives the kitchen time to accept a scheduled order.
	acceptBuffer = 10 * time.Minute
	// surgeHolds: a surge fee applies to slots this soon, not to later ones.
	surgeHolds = 2 * time.Hour
	// trackFor: a receiver's link stops working this long after the order ends.
	trackFor = 24 * time.Hour
)

const tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

var (
	errClosedNow    = newErr(http.StatusConflict, "restaurant_closed", "the restaurant is closed now")
	errSlotGone     = newErr(http.StatusConflict, "slot_unavailable", "that time isn't available any more; please pick another")
	errNoPickup     = newErr(http.StatusConflict, "pickup_unavailable", "this restaurant doesn't offer pickup")
	errPrepayPickup = newErr(http.StatusConflict, "prepay_only", "pickup orders are paid online or from the wallet")
	errPrepayHidden = newErr(http.StatusConflict, "prepay_only", "pay online or from the wallet to hide the bill")
	errSlotLocked   = newErr(http.StatusConflict, "too_late_to_change", "the kitchen already has this order, so its time can't be changed")
)

// Receiver is the person an order is sent to when it isn't the customer.
type Receiver struct {
	Name     string `json:"name"`
	Phone    string `json:"phone,omitempty"`
	Message  string `json:"message,omitempty"`
	HideBill bool   `json:"hide_bill"`
}

// SetWebURL gives the service the customer website's address, for tracking links.
func (s *Service) SetWebURL(u string) { s.webURL = strings.TrimRight(u, "/") }

func (c Cart) validateKind() error {
	switch c.Fulfilment {
	case "", Delivery:
	case Pickup:
		if c.TipPaise != 0 {
			return invalid("pickup orders have no delivery partner to tip")
		}
	default:
		return invalid("fulfilment must be delivery or pickup")
	}
	return validateSlot(c.ScheduledFor)
}

func validateSlot(at *time.Time) error {
	if at == nil {
		return nil
	}
	if !at.Truncate(SlotLength).Equal(*at) {
		return invalid("slots start on the hour or half hour")
	}
	if time.Until(*at) > maxAhead {
		return invalid("orders can be scheduled up to 3 days ahead")
	}
	return nil
}

// receiver checks and tidies the receiver; the zero value when there is none.
func (r PlaceRequest) receiver() (Receiver, error) {
	if r.Receiver == nil {
		return Receiver{}, nil
	}
	to := *r.Receiver
	to.Name, to.Message = strings.TrimSpace(to.Name), strings.TrimSpace(to.Message)
	if r.Fulfilment == Pickup {
		return to, invalid("orders for someone else are delivered, not picked up")
	}
	if n := utf8.RuneCountInString(to.Name); n < 1 || n > 60 {
		return to, invalid("the receiver's name is required (up to 60 characters)")
	}
	if utf8.RuneCountInString(to.Message) > 200 {
		return to, invalid("the message can be up to 200 characters")
	}
	p, err := phone.Normalize(to.Phone)
	if err != nil {
		return to, &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: err.Error(), Fields: map[string]string{"receiver.phone": err.Error()}}
	}
	to.Phone = p
	if to.HideBill && r.PaymentMethod == "cod" {
		return to, errPrepayHidden
	}
	return to, nil
}

// forPickup drops every fee that pays for a delivery.
func (p Pricing) forPickup() Pricing {
	p.BaseDeliveryPaise, p.PerKmPaise, p.SmallCartFeePaise, p.SurgeOn = 0, 0, 0, false
	return p
}

// releaseAt is when the kitchen hears about a scheduled order.
func releaseAt(slot *time.Time, etaMinutes int) *time.Time {
	if slot == nil {
		return nil
	}
	return ptr(slot.Add(-time.Duration(etaMinutes)*time.Minute - acceptBuffer))
}

// firstStatus is where an order starts once it is paid (or needs no payment).
func firstStatus(release *time.Time) string {
	if release != nil && release.After(time.Now()) {
		return StatusScheduled
	}
	return StatusPlaced
}

// announce tells other services about an order that has just been placed or
// scheduled. Only a placed one goes to the kitchen.
func announce(ctx context.Context, q *ordersdb.Queries, o ordersdb.OrdersOrder) error {
	if o.Status == StatusScheduled {
		return outbox(ctx, q, TopicOrderStatusChanged, o)
	}
	return outbox(ctx, q, TopicOrderPlaced, o)
}

// ReleaseScheduled sends due scheduled orders to their kitchens. Returns how many.
func (s *Service) ReleaseScheduled(ctx context.Context) (int, error) {
	ids, err := s.q.ListDueScheduled(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		_, err := s.transition(ctx, nil, ActorSystem, uuid.Nil, id, Change{To: StatusPlaced})
		if errors.Is(err, errNotAllowed) {
			continue // cancelled a moment ago
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RunScheduled calls ReleaseScheduled every 20 seconds until ctx ends.
func (s *Service) RunScheduled(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		if _, err := s.ReleaseScheduled(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: releasing scheduled orders", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Reschedule moves a scheduled order to another slot, before its kitchen has
// it. The price stays as it was.
func (s *Service) Reschedule(ctx context.Context, customerID, id uuid.UUID, slot time.Time) (*OrderView, error) {
	if err := validateSlot(&slot); err != nil {
		return nil, err
	}
	o, err := s.q.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && o.CustomerID != customerID {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if o.Status != StatusScheduled {
		return nil, errSlotLocked
	}
	items, err := s.q.ListItemsForOrders(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	lines := make([]CartLine, len(items))
	for i, it := range items {
		lines[i] = CartLine{ItemID: it.ItemID, Quantity: int(it.Quantity), AddonIDs: it.AddonIds}
		if it.VariantID.Valid {
			lines[i].VariantID = &it.VariantID.UUID
		}
	}
	// Outside the transaction: it calls the catalog.
	pc, err := s.catalog.PriceCheck(ctx, o.RestaurantID, lines, Destination{
		Point: geo.Point{Lat: o.DeliveryLat, Lng: o.DeliveryLng}, Pickup: o.Fulfilment == Pickup, At: &slot})
	if errors.Is(err, ErrRestaurantNotFound) {
		return nil, errRestaurantGone
	}
	if err != nil {
		return nil, err
	}
	release := releaseAt(&slot, int(o.EtaMinutes))
	if !pc.Restaurant.IsAcceptingOrders || serviceable(pc.Serviceability) != nil || release.Before(time.Now()) {
		return nil, errSlotGone
	}
	for _, l := range pc.Lines {
		if l.Problem != "" {
			return nil, errItemUnavailable // e.g. a breakfast dish moved to dinner
		}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		o, err := q.GetOrderForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if o.Status != StatusScheduled {
			return errSlotLocked
		}
		if err := q.Reschedule(ctx, ordersdb.RescheduleParams{ID: id, ScheduledFor: &slot, ReleaseAt: release}); err != nil {
			return err
		}
		if err := q.InsertStatusEvent(ctx, ordersdb.InsertStatusEventParams{
			OrderID: id, FromStatus: pgtype.Text{String: o.Status, Valid: true}, ToStatus: o.Status,
			ActorRole: ActorCustomer, ActorID: uuid.NullUUID{UUID: customerID, Valid: true},
			Note: "moved to " + slot.In(kolkata).Format("Mon 2 Jan, 3:04 PM"),
		}); err != nil {
			return err
		}
		o, err = q.GetOrder(ctx, id)
		if err != nil {
			return err
		}
		return outbox(ctx, q, TopicOrderStatusChanged, o)
	})
	if err != nil {
		return nil, err
	}
	return s.view(ctx, id, ActorCustomer)
}

// Tracking is what the receiver of someone else's order sees by link: no
// account, no address, and prices only if the sender lets them.
type Tracking struct {
	Code           string         `json:"code"`
	Status         string         `json:"status"`
	RestaurantName string         `json:"restaurant_name"`
	ReceiverName   string         `json:"receiver_name"`
	Message        string         `json:"message,omitempty"`
	Items          []TrackingItem `json:"items"`
	ScheduledFor   *time.Time     `json:"scheduled_for,omitempty"`
	ArriveBy       *time.Time     `json:"arrive_by,omitempty"`
	DeliveredAt    *time.Time     `json:"delivered_at,omitempty"`
	// DeliveryOTP is the code to tell the delivery partner, while it's on its way.
	DeliveryOTP string `json:"delivery_otp,omitempty"`
	// TotalPaise is left out when the sender hides the bill.
	TotalPaise *int64 `json:"total_paise,omitempty"`
	// CashDuePaise is what the receiver pays at the door.
	CashDuePaise int64 `json:"cash_due_paise"`
}

// TrackingItem is a dish without its price.
type TrackingItem struct {
	Name     string `json:"name"`
	Options  string `json:"options"`
	Quantity int32  `json:"quantity"`
	IsVeg    bool   `json:"is_veg"`
}

// Track opens a receiver's link.
func (s *Service) Track(ctx context.Context, token string) (*Tracking, error) {
	if len(token) != 24 {
		return nil, errNotFound
	}
	o, err := s.q.GetOrderByTrackToken(ctx, pgtype.Text{String: token, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	ended := o.DeliveredAt
	if ended == nil {
		ended = o.ClosedAt
	}
	if o.Status == StatusAwaitingPayment || ended != nil && time.Since(*ended) > trackFor {
		return nil, errNotFound
	}
	items, err := s.q.ListItemsForOrders(ctx, []uuid.UUID{o.ID})
	if err != nil {
		return nil, err
	}
	t := &Tracking{Code: o.Code, Status: o.Status, RestaurantName: o.RestaurantName, ReceiverName: o.ReceiverName, Message: o.GiftMessage,
		ScheduledFor: o.ScheduledFor, ArriveBy: arriveBy(o), DeliveredAt: o.DeliveredAt, Items: make([]TrackingItem, len(items))}
	for i, it := range items {
		t.Items[i] = TrackingItem{Name: it.Name, Options: it.Options, Quantity: it.Quantity, IsVeg: it.IsVeg}
	}
	if IsOpen(o.Status) {
		t.DeliveryOTP = o.DeliveryOtp
		if o.PaymentMethod == "cod" {
			t.CashDuePaise = o.TotalPaise
		}
	}
	if !o.HideBill {
		t.TotalPaise = &o.TotalPaise
	}
	return t, nil
}

func (h *Handler) reschedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		ScheduledFor time.Time `json:"scheduled_for"`
	}
	if !decode(w, r, &b) {
		return
	}
	o, err := h.svc.Reschedule(r.Context(), customerID(r), id, b.ScheduledFor)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (h *Handler) track(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Track(r.Context(), chi.URLParam(r, "token"))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	httpx.JSON(w, http.StatusOK, t)
}
