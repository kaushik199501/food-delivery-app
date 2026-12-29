package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Order safeguards (#23): when a customer may still cancel, who pays when an
// order fails, and how many refunds one customer can get a month.

// Who caused a cancelled or rejected order.
const (
	FaultCustomer   = "customer"
	FaultRestaurant = "restaurant"
	FaultRider      = "rider"
	FaultPlatform   = "platform"
)

// Faults lists every fault an admin can pick.
var Faults = []string{FaultCustomer, FaultRestaurant, FaultRider, FaultPlatform}

// Safeguards are the admin-editable rules (orders.settings key "safeguards").
type Safeguards struct {
	// CancelGraceSeconds: after placing, the customer can cancel for this
	// long even if the restaurant has already accepted (an instant accept
	// shouldn't take away a slip of the thumb). Before acceptance they can
	// always cancel.
	CancelGraceSeconds int `json:"cancel_grace_seconds"`
	// RestaurantFaultPenaltyPct of the food is charged to a restaurant that
	// cancels an order after accepting it. Rejecting before accepting costs
	// nothing (but counts against it in restaurant operations, #29).
	RestaurantFaultPenaltyPct int `json:"restaurant_fault_penalty_pct"`
	// Monthly limits on refunds per customer, counting every refund since the
	// 1st of the month (Kolkata). Automatic refunds for complaints (#27) stop
	// at these and go to a person; staff see the count before refunding.
	MonthlyRefundCount int   `json:"monthly_refund_count"`
	MonthlyRefundPaise int64 `json:"monthly_refund_paise"`
}

// DefaultSafeguards are the built-in rules.
func DefaultSafeguards() Safeguards {
	return Safeguards{CancelGraceSeconds: 60, RestaurantFaultPenaltyPct: 10, MonthlyRefundCount: 3, MonthlyRefundPaise: 100000}
}

// Validate keeps the rules sensible.
func (g Safeguards) Validate() error {
	switch {
	case g.CancelGraceSeconds < 0 || g.CancelGraceSeconds > 600:
		return fmt.Errorf("%w: free-cancel time must be 0 to 600 seconds", settings.ErrInvalid)
	case g.RestaurantFaultPenaltyPct < 0 || g.RestaurantFaultPenaltyPct > 50:
		return fmt.Errorf("%w: restaurant penalty must be 0 to 50%%", settings.ErrInvalid)
	case g.MonthlyRefundCount < 1 || g.MonthlyRefundCount > 50:
		return fmt.Errorf("%w: refunds a month must be 1 to 50", settings.ErrInvalid)
	case g.MonthlyRefundPaise < 10000 || g.MonthlyRefundPaise > 10_000_000:
		return fmt.Errorf("%w: refund amount a month must be ₹100 to ₹1,00,000", settings.ErrInvalid)
	}
	return nil
}

// kitchenStarted: the restaurant has accepted, so food is being made.
func kitchenStarted(status string) bool {
	return status == StatusAccepted || status == StatusReady || status == StatusPickedUp
}

// cancelDeadline is when the customer's own cancel button stops working for
// an accepted order (nil: not applicable).
func cancelDeadline(o ordersdb.OrdersOrder, g Safeguards) *time.Time {
	if o.Status != StatusAccepted {
		return nil
	}
	t := o.PlacedAt.Add(time.Duration(g.CancelGraceSeconds) * time.Second)
	return &t
}

// customerCanCancel: before the restaurant accepts, or within the grace time.
func customerCanCancel(o ordersdb.OrdersOrder, g Safeguards, now time.Time) bool {
	if o.PartyID.Valid {
		return false // called off through the party, before the kitchen starts (#43)
	}
	switch o.Status {
	case StatusAwaitingPayment, StatusScheduled, StatusPlaced:
		return true
	case StatusAccepted:
		return now.Before(*cancelDeadline(o, g))
	}
	return false
}

// Settlement is the money outcome of a cancelled or rejected order.
type Settlement struct {
	Fault       string
	RefundPaise int64
	// The restaurant made food nobody will eat: it is paid its share anyway
	// (by the platform, or out of what the customer paid).
	RestaurantCompensated  bool
	RestaurantPenaltyPaise int64
}

// Settle applies the refund rules. started says whether the kitchen had
// started (a customer cancel within the grace time counts as not started).
//
//	fault       before the kitchen starts   after it starts
//	customer    full refund                 no refund; restaurant paid for the food
//	restaurant  full refund                 full refund; restaurant pays a penalty
//	rider       full refund                 full refund; restaurant paid for the food
//	platform    full refund                 full refund; restaurant paid for the food
//
// Nothing is refunded for an order that wasn't paid (cash on delivery, unpaid online).
func Settle(o ordersdb.OrdersOrder, fault string, started bool, g Safeguards) Settlement {
	paid := int64(0)
	if o.PaymentStatus == "paid" {
		paid = o.TotalPaise
	}
	out := Settlement{Fault: fault, RefundPaise: paid}
	if !started {
		return out
	}
	food := o.ItemsTotalPaise - o.RestaurantDiscountPaise
	switch fault {
	case FaultCustomer:
		out.RefundPaise = 0
		out.RestaurantCompensated = true
	case FaultRestaurant:
		out.RestaurantPenaltyPaise = food * int64(g.RestaurantFaultPenaltyPct) / 100
	default:
		out.RestaurantCompensated = true
	}
	return out
}

// RefundUse is a customer's refunds this month against the limits.
type RefundUse struct {
	Count      int   `json:"count"`
	Paise      int64 `json:"paise"`
	LimitCount int   `json:"limit_count"`
	LimitPaise int64 `json:"limit_paise"`
	// Over means another refund would pass a limit; automatic refunds stop.
	Over bool `json:"over"`
}

// monthStart is the 1st of the month in Kolkata.
func monthStart(now time.Time) time.Time {
	k := now.In(kolkata)
	return time.Date(k.Year(), k.Month(), 1, 0, 0, 0, 0, kolkata)
}

// RefundUse reports a customer's refunds since the 1st of the month.
func (s *Service) RefundUse(ctx context.Context, customerID uuid.UUID) (RefundUse, error) {
	g := s.Safeguards(ctx)
	r, err := s.q.CustomerRefundsSince(ctx, ordersdb.CustomerRefundsSinceParams{CustomerID: customerID, Since: ptr(monthStart(time.Now()))})
	if err != nil {
		return RefundUse{}, err
	}
	return RefundUse{
		Count: int(r.N), Paise: r.Paise, LimitCount: g.MonthlyRefundCount, LimitPaise: g.MonthlyRefundPaise,
		Over: int(r.N) >= g.MonthlyRefundCount || r.Paise >= g.MonthlyRefundPaise,
	}, nil
}

// AllowsAutoRefund says whether an automatic refund of amount stays within
// the customer's monthly limits (used by support, #27).
func (u RefundUse) AllowsAutoRefund(amount int64) bool {
	return u.Count+1 <= u.LimitCount && u.Paise+amount <= u.LimitPaise
}

// Safeguards are the rules in force now.
func (s *Service) Safeguards(ctx context.Context) Safeguards { return s.guards.Get(ctx) }

// SetSafeguards saves new rules from an admin.
func (s *Service) SetSafeguards(ctx context.Context, g Safeguards, by uuid.UUID) (Safeguards, error) {
	if err := s.guards.Put(ctx, g, by); err != nil {
		if errors.Is(err, settings.ErrInvalid) {
			return g, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return g, err
	}
	return g, nil
}

var errKitchenStarted = newErr(http.StatusConflict, "kitchen_started",
	"the kitchen has started cooking, so this order can't be cancelled from the app; our support team can help")

// faultFor decides who caused a cancel or reject.
func faultFor(actor, to string, asked string) (string, error) {
	switch {
	case actor == ActorCustomer:
		return FaultCustomer, nil
	case actor == ActorRestaurant || to == StatusRejected:
		return FaultRestaurant, nil
	case actor == ActorAdmin:
		if !slices.Contains(Faults, asked) {
			return "", invalid("say who caused it: customer, restaurant, rider or platform")
		}
		return asked, nil
	}
	return FaultCustomer, nil // system: payment not completed in time
}

func ptr[T any](v T) *T { return &v }
