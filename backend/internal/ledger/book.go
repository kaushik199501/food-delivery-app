package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

// OrderEvent is the part of the order service's event the ledger books.
type OrderEvent struct {
	OrderID          uuid.UUID  `json:"order_id"`
	Code             string     `json:"code"`
	Status           string     `json:"status"`
	CustomerID       uuid.UUID  `json:"customer_id"`
	RestaurantID     uuid.UUID  `json:"restaurant_id"`
	RiderID          *uuid.UUID `json:"rider_id,omitempty"`
	ItemsTotalPaise  int64      `json:"items_total_paise"`
	DeliveryFeePaise int64      `json:"delivery_fee_paise"`
	PlatformFeePaise int64      `json:"platform_fee_paise"`
	TaxPaise         int64      `json:"tax_paise"`
	TipPaise         int64      `json:"tip_paise"`
	DiscountPaise    int64      `json:"discount_paise"`
	// Added in #21 (0 on older events).
	SmallCartFeePaise       int64 `json:"small_cart_fee_paise"`
	SurgeFeePaise           int64 `json:"surge_fee_paise"`
	RestaurantDiscountPaise int64 `json:"restaurant_discount_paise"`
	// Added in #22: where a refund went, "source" or "wallet".
	RefundTo      string `json:"refund_to"`
	TotalPaise    int64  `json:"total_paise"`
	PaymentMethod string `json:"payment_method"`
	PaymentStatus string `json:"payment_status"`
}

// DecodeOrderEvent parses a Kafka message from the orders service.
func DecodeOrderEvent(b []byte) (OrderEvent, error) {
	var e OrderEvent
	err := json.Unmarshal(b, &e)
	return e, err
}

// Errors that mean the event itself is wrong. Retrying can't fix them, so
// HandleMessage records the event for an admin and moves on.
var (
	ErrNoRider  = errors.New("ledger: delivered order has no rider")
	ErrBadEvent = errors.New("ledger: event bill doesn't add up")
)

func permanent(err error) bool {
	return errors.Is(err, ErrNoRider) || errors.Is(err, ErrBadEvent) || errors.Is(err, ErrUnbalanced)
}

// HandleMessage books one Kafka message. Outages (database, dispatch) come
// back as errors so the message is retried; bad data is recorded in
// ledger.rejected_events and skipped.
func (s *Service) HandleMessage(ctx context.Context, topic string, value []byte) error {
	e, err := DecodeOrderEvent(value)
	if err == nil {
		err = s.HandleOrderEvent(ctx, e)
	} else {
		err = fmt.Errorf("%w: %v", ErrBadEvent, err)
	}
	if err == nil || !permanent(err) {
		return err
	}
	s.log.Error("ledger: event rejected", "topic", topic, "order_id", e.OrderID, "err", err)
	if !json.Valid(value) {
		value, _ = json.Marshal(map[string]string{"raw": string(value)})
	}
	return s.q.InsertRejectedEvent(ctx, ledgerdb.InsertRejectedEventParams{
		Topic: topic, OrderID: uuid.NullUUID{UUID: e.OrderID, Valid: e.OrderID != uuid.Nil}, Reason: err.Error(), Payload: value,
	})
}

// HandleOrderEvent books what an order change means for money. Safe to
// replay: each entry kind is written at most once per order.
func (s *Service) HandleOrderEvent(ctx context.Context, e OrderEvent) error {
	switch {
	case e.Status == "placed" && (e.PaymentMethod == "online" || e.PaymentMethod == "wallet") && e.PaymentStatus == "paid":
		_, err := s.Post(ctx, KindPaymentCaptured, e.OrderID, "Online payment for "+e.Code, s.capture(e))
		return err
	case e.Status == "delivered":
		if e.RiderID == nil {
			return ErrNoRider
		}
		if e.RestaurantDiscountPaise < 0 || e.RestaurantDiscountPaise > e.DiscountPaise || e.RestaurantDiscountPaise > e.ItemsTotalPaise {
			return fmt.Errorf("%w: %s restaurant discount %d out of range", ErrBadEvent, e.OrderID, e.RestaurantDiscountPaise)
		}
		if sum := e.ItemsTotalPaise + e.DeliveryFeePaise + e.PlatformFeePaise + e.SmallCartFeePaise + e.SurgeFeePaise + e.TaxPaise + e.TipPaise - e.DiscountPaise; sum != e.TotalPaise || e.TotalPaise <= 0 {
			return fmt.Errorf("%w: %s parts sum to %d, total %d", ErrBadEvent, e.OrderID, sum, e.TotalPaise)
		}
		if _, err := s.Post(ctx, KindOrderDelivered, e.OrderID, "Delivered "+e.Code, s.delivered(e)); err != nil {
			return err
		}
		riderID, payout, err := s.trips.Payout(ctx, e.OrderID)
		if err != nil {
			return fmt.Errorf("ledger: trip payout for %s: %w", e.OrderID, err)
		}
		_, err = s.Post(ctx, KindRiderPayout, e.OrderID, "Trip pay for "+e.Code, []Line{
			dr(accRiderPayouts, payout),
			cr(accRiderPayable(riderID), payout),
		})
		return err
	case (e.Status == "cancelled" || e.Status == "rejected") && e.PaymentStatus == "refunded":
		to := accGateway // back to the card/UPI it came from
		if e.RefundTo == "wallet" || e.PaymentMethod == "wallet" {
			to = accWallet(e.CustomerID)
		}
		_, err := s.Post(ctx, KindRefund, e.OrderID, "Refund for "+e.Code, []Line{
			dr(accPrepaid(e.CustomerID), e.TotalPaise),
			cr(to, e.TotalPaise),
		})
		return err
	}
	return nil
}

// capture books money paid before delivery: from the gateway, or out of
// the customer's wallet.
func (s *Service) capture(e OrderEvent) []Line {
	from := accGateway
	if e.PaymentMethod == "wallet" {
		from = accWallet(e.CustomerID)
	}
	return []Line{dr(from, e.TotalPaise), cr(accPrepaid(e.CustomerID), e.TotalPaise)}
}

// Split is how a delivered order's money divides. Exported for tests and
// the restaurant's statement.
type Split struct {
	CommissionPaise    int64
	CommissionGSTPaise int64
	RestaurantPaise    int64
}

// SplitItems works out the restaurant's share of the item total.
func (r Rules) SplitItems(itemsPaise int64) Split {
	c := pct(itemsPaise, r.CommissionBasisPoints)
	g := pct(c, r.CommissionGSTBasisPoints)
	return Split{CommissionPaise: c, CommissionGSTPaise: g, RestaurantPaise: itemsPaise - c - g}
}

// delivered books the customer's money out to everyone it belongs to:
//
//	Dr customer prepaid (online) or rider cash (COD)   total
//	Dr platform discounts                              discount - restaurant-funded part
//	Cr restaurant payable                              food - commission - GST on commission
//	Cr platform commission                             commission
//	Cr GST collected                                   order GST + GST on commission
//	Cr delivery fees                                   delivery + surge
//	Cr platform fees                                   platform + small cart
//	Cr rider payable                                   tip (all of it goes to the rider)
//
// "food" is the item total less the discount the restaurant pays for: a
// restaurant-funded coupon lowers what the restaurant earns, and commission
// is charged on what the restaurant actually sold for.
func (s *Service) delivered(e OrderEvent) []Line {
	sp := s.rules.SplitItems(e.ItemsTotalPaise - e.RestaurantDiscountPaise)
	from := accPrepaid(e.CustomerID)
	if e.PaymentMethod == "cod" {
		from = accRiderCash(*e.RiderID)
	}
	return []Line{
		dr(from, e.TotalPaise),
		dr(accDiscounts, e.DiscountPaise-e.RestaurantDiscountPaise),
		cr(accRestaurant(e.RestaurantID), sp.RestaurantPaise),
		cr(accCommission, sp.CommissionPaise),
		cr(accGST, e.TaxPaise+sp.CommissionGSTPaise),
		cr(accDeliveryFees, e.DeliveryFeePaise+e.SurgeFeePaise),
		cr(accPlatformFees, e.PlatformFeePaise+e.SmallCartFeePaise),
		cr(accRiderPayable(*e.RiderID), e.TipPaise),
	}
}
