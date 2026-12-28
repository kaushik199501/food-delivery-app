package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// TopicTip carries tips added after delivery (#28).
const TopicTip = "order.tip"

// KindAfterTip is a tip added after delivery (one per order).
const KindAfterTip = "after_delivery_tip"

// TipEvent is the part of orders.TipEvent the ledger needs.
type TipEvent struct {
	OrderID     uuid.UUID `json:"order_id"`
	Code        string    `json:"code"`
	CustomerID  uuid.UUID `json:"customer_id"`
	RiderID     uuid.UUID `json:"rider_id"`
	AmountPaise int64     `json:"amount_paise"`
	Method      string    `json:"method"` // wallet or online
	At          time.Time `json:"at"`
}

// HandleTip books a tip added after delivery: all of it is the rider's.
//
//	Dr gateway (online) or the customer's wallet, Cr rider payable
func (s *Service) HandleTip(ctx context.Context, e TipEvent) error {
	if e.OrderID == uuid.Nil || e.RiderID == uuid.Nil || e.AmountPaise <= 0 || (e.Method != "wallet" && e.Method != "online") {
		return fmt.Errorf("%w: tip for %s", ErrBadEvent, e.OrderID)
	}
	from := accGateway
	if e.Method == "wallet" {
		from = accWallet(e.CustomerID)
	}
	_, err := s.Post(ctx, KindAfterTip, e.OrderID, "Tip after delivery for "+e.Code, []Line{
		dr(from, e.AmountPaise),
		cr(accRiderPayable(e.RiderID), e.AmountPaise),
	})
	return err
}

func decodeTip(b []byte) (TipEvent, error) {
	var e TipEvent
	if err := json.Unmarshal(b, &e); err != nil {
		return e, fmt.Errorf("%w: %v", ErrBadEvent, err)
	}
	return e, nil
}
