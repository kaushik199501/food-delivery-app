package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
	RefundTo string `json:"refund_to"`
	// Added in #23 for cancelled/rejected orders. Older events have
	// RefundPaise 0 with payment_status "refunded": the whole total went back.
	Fault                  string `json:"fault"`
	RefundPaise            int64  `json:"refund_paise"`
	RestaurantCompensated  bool   `json:"restaurant_compensated"`
	RestaurantPenaltyPaise int64  `json:"restaurant_penalty_paise"`
	TotalPaise             int64  `json:"total_paise"`
	PaymentMethod          string `json:"payment_method"`
	PaymentStatus          string `json:"payment_status"`
	// Added in #24: customer_unreachable means the rider took the food to the
	// door and nobody came; the trip is still paid.
	CancelReason string `json:"cancel_reason"`
	// Added in #25: GST on the food alone (paid by us under section 9(5)); the
	// rest of TaxPaise is GST on our fees. Older events have 0.
	FoodTaxPaise int64 `json:"food_tax_paise"`
	// Added in #36: "pickup" orders are prepaid and have no rider; the same
	// goes for "restaurant" (#43), a party the restaurant brings itself.
	Fulfilment string `json:"fulfilment"`
	// Added in #40: the part of the discount a membership gave.
	MemberSavingPaise int64     `json:"member_saving_paise"`
	At                time.Time `json:"at"`
}

// MoneyEvent is a rider money event from dispatch (topic dispatch.rider_money).
type MoneyEvent struct {
	Kind        string    `json:"kind"` // cash_deposit, incentive
	Ref         uuid.UUID `json:"ref"`
	RiderID     uuid.UUID `json:"rider_id"`
	AmountPaise int64     `json:"amount_paise"`
	Memo        string    `json:"memo"`
}

// TopicRiderMoney is where dispatch publishes MoneyEvents.
const TopicRiderMoney = "dispatch.rider_money"

// HandleMoneyEvent books a cash deposit or a bonus:
//
//	rider_cash_deposit  Dr cash handed in, Cr rider cash     (the rider holds less)
//	rider_incentive     Dr rider bonuses,  Cr rider payable  (we owe the rider more)
func (s *Service) HandleMoneyEvent(ctx context.Context, e MoneyEvent) error {
	if e.Ref == uuid.Nil || e.RiderID == uuid.Nil || e.AmountPaise <= 0 {
		return fmt.Errorf("%w: rider money event %s has no ref, rider or amount", ErrBadEvent, e.Ref)
	}
	var err error
	switch e.Kind {
	case "cash_deposit":
		_, err = s.Post(ctx, KindCashDeposit, e.Ref, e.Memo, []Line{dr(accCashDeposits, e.AmountPaise), cr(accRiderCash(e.RiderID), e.AmountPaise)})
	case "incentive":
		_, err = s.Post(ctx, KindRiderIncentive, e.Ref, e.Memo, []Line{dr(accRiderIncentives, e.AmountPaise), cr(accRiderPayable(e.RiderID), e.AmountPaise)})
	default:
		err = fmt.Errorf("%w: unknown rider money kind %q", ErrBadEvent, e.Kind)
	}
	return err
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
	var e OrderEvent
	var err error
	if topic == TopicTicket {
		var t TicketEvent
		if t, err = decodeTicket(value); err == nil {
			e.OrderID = t.OrderID
			err = s.HandleTicket(ctx, t)
		}
	} else if topic == TopicTip {
		var t TipEvent
		if t, err = decodeTip(value); err == nil {
			e.OrderID = t.OrderID
			err = s.HandleTip(ctx, t)
		}
	} else if topic == TopicPurchase {
		var p PurchaseEvent
		if err = json.Unmarshal(value, &p); err == nil {
			e.OrderID = p.ID
			err = s.HandlePurchase(ctx, p)
		} else {
			err = fmt.Errorf("%w: %v", ErrBadEvent, err)
		}
	} else if topic == TopicRiderMoney {
		var m MoneyEvent
		if err = json.Unmarshal(value, &m); err == nil {
			e.OrderID = m.Ref
			err = s.HandleMoneyEvent(ctx, m)
		} else {
			err = fmt.Errorf("%w: %v", ErrBadEvent, err)
		}
	} else if e, err = DecodeOrderEvent(value); err == nil {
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
	case (e.Status == "placed" || e.Status == "scheduled") && (e.PaymentMethod == "online" || e.PaymentMethod == "wallet") && e.PaymentStatus == "paid":
		_, err := s.Post(ctx, KindPaymentCaptured, e.OrderID, "Online payment for "+e.Code, s.capture(e))
		return err
	case e.Status == "delivered":
		pickup := e.Fulfilment == "pickup" || e.Fulfilment == "restaurant"
		if e.RiderID == nil && !pickup {
			return ErrNoRider
		}
		if pickup && (e.PaymentMethod == "cod" || e.TipPaise != 0) {
			return fmt.Errorf("%w: %s is a pickup order with cash or a tip", ErrBadEvent, e.OrderID)
		}
		if e.RestaurantDiscountPaise < 0 || e.RestaurantDiscountPaise > e.DiscountPaise || e.RestaurantDiscountPaise > e.ItemsTotalPaise {
			return fmt.Errorf("%w: %s restaurant discount %d out of range", ErrBadEvent, e.OrderID, e.RestaurantDiscountPaise)
		}
		if e.MemberSavingPaise < 0 || e.MemberSavingPaise+e.RestaurantDiscountPaise > e.DiscountPaise {
			return fmt.Errorf("%w: %s membership saving %d out of range", ErrBadEvent, e.OrderID, e.MemberSavingPaise)
		}
		if sum := e.ItemsTotalPaise + e.DeliveryFeePaise + e.PlatformFeePaise + e.SmallCartFeePaise + e.SurgeFeePaise + e.TaxPaise + e.TipPaise - e.DiscountPaise; sum != e.TotalPaise || e.TotalPaise <= 0 {
			return fmt.Errorf("%w: %s parts sum to %d, total %d", ErrBadEvent, e.OrderID, sum, e.TotalPaise)
		}
		rules, err := s.rulesFor(ctx, e.RestaurantID)
		if err != nil {
			return err
		}
		lines, sale := s.delivered(e, rules)
		if _, err := s.PostWith(ctx, KindOrderDelivered, e.OrderID, "Delivered "+e.Code, lines, sale); err != nil {
			return err
		}
		if pickup {
			return nil
		}
		return s.payTrip(ctx, e, "Trip pay for "+e.Code)
	case e.Status == "cancelled" || e.Status == "rejected":
		if err := s.failed(ctx, e); err != nil {
			return err
		}
		if e.CancelReason == "customer_unreachable" && e.RiderID != nil {
			return s.payTrip(ctx, e, "Trip pay for "+e.Code+" (customer not reachable)")
		}
	}
	return nil
}

// payTrip books what dispatch says the trip paid the rider.
func (s *Service) payTrip(ctx context.Context, e OrderEvent, memo string) error {
	riderID, payout, err := s.trips.Payout(ctx, e.OrderID)
	if err != nil {
		return fmt.Errorf("ledger: trip payout for %s: %w", e.OrderID, err)
	}
	_, err = s.Post(ctx, KindRiderPayout, e.OrderID, memo, []Line{
		dr(accRiderPayouts, payout),
		cr(accRiderPayable(riderID), payout),
	})
	return err
}

// failed books a cancelled or rejected order (#23 rules, decided by orders):
//
//	refund               Dr customer prepaid, Cr gateway or wallet     (refund_paise)
//	cancellation_kept    Dr customer prepaid, Cr cancellation fees     (paid and not refunded)
//	restaurant_compensation  Dr cancellation costs, Cr restaurant payable (its share of the food)
//	restaurant_penalty   Dr restaurant payable, Cr restaurant penalties
func (s *Service) failed(ctx context.Context, e OrderEvent) error {
	refund := e.RefundPaise
	if refund == 0 && e.PaymentStatus == "refunded" {
		refund = e.TotalPaise // events from before #23
	}
	if refund < 0 || refund > e.TotalPaise || e.RestaurantPenaltyPaise < 0 || e.RestaurantPenaltyPaise > e.ItemsTotalPaise {
		return fmt.Errorf("%w: %s refund %d / penalty %d out of range", ErrBadEvent, e.OrderID, refund, e.RestaurantPenaltyPaise)
	}
	if refund > 0 {
		to := accGateway // back to the card/UPI it came from
		if e.RefundTo == "wallet" || e.PaymentMethod == "wallet" {
			to = accWallet(e.CustomerID)
		}
		if _, err := s.Post(ctx, KindRefund, e.OrderID, "Refund for "+e.Code, []Line{
			dr(accPrepaid(e.CustomerID), refund),
			cr(to, refund),
		}); err != nil {
			return err
		}
	}
	prepaid := e.PaymentMethod != "cod" && (e.PaymentStatus == "paid" || e.PaymentStatus == "refunded")
	if kept := e.TotalPaise - refund; prepaid && kept > 0 {
		if _, err := s.Post(ctx, KindCancellationKept, e.OrderID, "Kept on late cancellation of "+e.Code, []Line{
			dr(accPrepaid(e.CustomerID), kept),
			cr(accCancellationFees, kept),
		}); err != nil {
			return err
		}
	}
	if e.RestaurantCompensated {
		rules, err := s.rulesFor(ctx, e.RestaurantID)
		if err != nil {
			return err
		}
		share := rules.SplitItems(e.ItemsTotalPaise - e.RestaurantDiscountPaise).RestaurantPaise
		if _, err := s.PostWith(ctx, KindCompensation, e.OrderID, "Food made for failed order "+e.Code, []Line{
			dr(accCancellationCosts, share),
			cr(accRestaurant(e.RestaurantID), share),
		}, adjustment(e, "compensation", share)); err != nil {
			return err
		}
	}
	if p := e.RestaurantPenaltyPaise; p > 0 {
		if _, err := s.PostWith(ctx, KindRestaurantPenalty, e.OrderID, "Penalty for cancelling "+e.Code, []Line{
			dr(accRestaurant(e.RestaurantID), p),
			cr(accPenalties, p),
		}, adjustment(e, "penalty", -p)); err != nil {
			return err
		}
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
//	Dr platform discounts                              discount - restaurant-funded part - membership's part
//	Dr membership benefits                             the membership's part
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
func (s *Service) delivered(e OrderEvent, rules Rules) ([]Line, func(context.Context, *ledgerdb.Queries) error) {
	food := e.ItemsTotalPaise - e.RestaurantDiscountPaise
	sp := rules.SplitItems(food)
	from := accPrepaid(e.CustomerID)
	if e.PaymentMethod == "cod" {
		from = accRiderCash(*e.RiderID)
	}
	lines := []Line{
		dr(from, e.TotalPaise),
		dr(accDiscounts, e.DiscountPaise-e.RestaurantDiscountPaise-e.MemberSavingPaise),
		dr(accMemberBenefits, e.MemberSavingPaise),
		cr(accRestaurant(e.RestaurantID), sp.RestaurantPaise),
		cr(accCommission, sp.CommissionPaise),
		cr(accGST, e.TaxPaise+sp.CommissionGSTPaise),
		cr(accDeliveryFees, e.DeliveryFeePaise+e.SurgeFeePaise),
		cr(accPlatformFees, e.PlatformFeePaise+e.SmallCartFeePaise),
	}
	if e.RiderID != nil {
		lines = append(lines, cr(accRiderPayable(*e.RiderID), e.TipPaise))
	}
	foodGST := e.FoodTaxPaise
	if foodGST == 0 && e.TaxPaise > 0 {
		// Events from before #25: 5% of the food, never more than the tax.
		foodGST = min(e.TaxPaise, pct(max(e.ItemsTotalPaise-e.DiscountPaise, 0), 500))
	}
	sale := func(ctx context.Context, q *ledgerdb.Queries) error {
		return q.InsertRestaurantLine(ctx, ledgerdb.InsertRestaurantLineParams{
			RestaurantID: e.RestaurantID, OrderID: e.OrderID, OrderCode: e.Code, Kind: "sale", At: eventTime(e),
			FoodPaise: food, FoodGstPaise: foodGST, FeesGstPaise: e.TaxPaise - foodGST,
			CommissionPaise: sp.CommissionPaise, CommissionGstPaise: sp.CommissionGSTPaise, NetPaise: sp.RestaurantPaise,
		})
	}
	return lines, sale
}

// adjustment records a compensation (positive) or penalty (negative) on the
// restaurant's next payout.
func adjustment(e OrderEvent, kind string, net int64) func(context.Context, *ledgerdb.Queries) error {
	return func(ctx context.Context, q *ledgerdb.Queries) error {
		return q.InsertRestaurantLine(ctx, ledgerdb.InsertRestaurantLineParams{
			RestaurantID: e.RestaurantID, OrderID: e.OrderID, OrderCode: e.Code, Kind: kind, At: eventTime(e), NetPaise: net,
		})
	}
}

func eventTime(e OrderEvent) time.Time {
	if e.At.IsZero() {
		return time.Now()
	}
	return e.At
}
