package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// TopicTicket carries complaint decisions from orders (#27).
const TopicTicket = "order.ticket"

// Entry kinds for complaints. An order has at most one complaint, so each
// is written at most once per order, like the other kinds.
const (
	KindSupportRefund   = "support_refund"
	KindComplaintCharge = "complaint_charge"
	KindComplaintWaived = "complaint_waived"
)

var (
	accSupportRefunds      = platform("support_refunds", "expense", "Refunds for complaints")
	accComplaintRecoveries = platform("complaint_recoveries", "revenue", "Charged to restaurants for complaints")
)

// TicketEvent is the part of orders.TicketEvent the ledger needs.
type TicketEvent struct {
	Action                string    `json:"action"` // resolved, charge_waived
	OrderID               uuid.UUID `json:"order_id"`
	Code                  string    `json:"code"`
	CustomerID            uuid.UUID `json:"customer_id"`
	RestaurantID          uuid.UUID `json:"restaurant_id"`
	RefundPaise           int64     `json:"refund_paise"`
	RefundTo              string    `json:"refund_to"`
	RestaurantChargePaise int64     `json:"restaurant_charge_paise"`
	At                    time.Time `json:"at"`
}

// HandleTicket books a complaint decision:
//
//	support_refund    Dr refunds for complaints, Cr gateway or the customer's wallet
//	complaint_charge  Dr restaurant payable, Cr complaint recoveries (on its next payout)
//	complaint_waived  the charge given back after the restaurant's dispute
func (s *Service) HandleTicket(ctx context.Context, e TicketEvent) error {
	if e.OrderID == uuid.Nil || e.RefundPaise < 0 || e.RestaurantChargePaise < 0 || e.RestaurantChargePaise > e.RefundPaise {
		return fmt.Errorf("%w: ticket for %s refund %d charge %d", ErrBadEvent, e.OrderID, e.RefundPaise, e.RestaurantChargePaise)
	}
	oe := OrderEvent{OrderID: e.OrderID, Code: e.Code, RestaurantID: e.RestaurantID, At: e.At}
	switch e.Action {
	case "resolved":
		if e.RefundPaise > 0 {
			to := accGateway
			if e.RefundTo == "wallet" {
				to = accWallet(e.CustomerID)
			}
			if _, err := s.Post(ctx, KindSupportRefund, e.OrderID, "Complaint refund for "+e.Code, []Line{
				dr(accSupportRefunds, e.RefundPaise),
				cr(to, e.RefundPaise),
			}); err != nil {
				return err
			}
		}
		if c := e.RestaurantChargePaise; c > 0 {
			_, err := s.PostWith(ctx, KindComplaintCharge, e.OrderID, "Complaint charge for "+e.Code, []Line{
				dr(accRestaurant(e.RestaurantID), c),
				cr(accComplaintRecoveries, c),
			}, adjustment(oe, "complaint", -c))
			return err
		}
	case "charge_waived":
		if c := e.RestaurantChargePaise; c > 0 {
			_, err := s.PostWith(ctx, KindComplaintWaived, e.OrderID, "Complaint charge given back for "+e.Code, []Line{
				dr(accComplaintRecoveries, c),
				cr(accRestaurant(e.RestaurantID), c),
			}, adjustment(oe, "complaint_waived", c))
			return err
		}
	default:
		return fmt.Errorf("%w: unknown ticket action %q", ErrBadEvent, e.Action)
	}
	return nil
}

func decodeTicket(b []byte) (TicketEvent, error) {
	var e TicketEvent
	if err := json.Unmarshal(b, &e); err != nil {
		return e, fmt.Errorf("%w: %v", ErrBadEvent, err)
	}
	return e, nil
}
