package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// TopicPurchase carries things customers buy that aren't orders (#40).
const TopicPurchase = "customer.purchase"

// PurchaseEvent is the part of orders.PurchaseEvent the ledger needs.
type PurchaseEvent struct {
	Event       string    `json:"event"`
	Kind        string    `json:"kind"`
	ID          uuid.UUID `json:"id"`
	CustomerID  uuid.UUID `json:"customer_id"`
	AmountPaise int64     `json:"amount_paise"`
	Method      string    `json:"method"`
	RefundTo    string    `json:"refund_to"`
	Name        string    `json:"name"`
	At          time.Time `json:"at"`
}

// feesGSTBasisPoints is the 18% GST inside a membership's price.
const feesGSTBasisPoints = 1800

// withoutGST splits a price that includes GST into what we earn and the tax.
func withoutGST(paise int64) (net, gst int64) {
	net = (paise*10000 + (10000+feesGSTBasisPoints)/2) / (10000 + feesGSTBasisPoints)
	return net, paise - net
}

// HandlePurchase books a purchase or its refund:
//
//	membership_sold    Dr gateway or the customer's wallet, Cr membership fees, Cr GST collected
//	membership_refund  the same the other way round
//
// The whole price counts as earned on the day it is paid; an accountant may
// spread it over the period at year end.
func (s *Service) HandlePurchase(ctx context.Context, e PurchaseEvent) error {
	if e.Event != "paid" && e.Event != "refunded" {
		return nil // a reminder: no money moved
	}
	if e.Kind != "membership" || e.ID == uuid.Nil || e.CustomerID == uuid.Nil || e.AmountPaise <= 0 || (e.Method != "wallet" && e.Method != "online") {
		return fmt.Errorf("%w: purchase %s", ErrBadEvent, e.ID)
	}
	net, gst := withoutGST(e.AmountPaise)
	from := accGateway
	if e.Event == "paid" {
		if e.Method == "wallet" {
			from = accWallet(e.CustomerID)
		}
		_, err := s.Post(ctx, KindMembershipSold, e.ID, e.Name+" membership", []Line{
			dr(from, e.AmountPaise), cr(accMemberFees, net), cr(accGST, gst),
		})
		return err
	}
	if e.RefundTo == "wallet" {
		from = accWallet(e.CustomerID)
	}
	_, err := s.Post(ctx, KindMembershipRefund, e.ID, "Refund of "+e.Name+" membership", []Line{
		dr(accMemberFees, net), dr(accGST, gst), cr(from, e.AmountPaise),
	})
	return err
}
