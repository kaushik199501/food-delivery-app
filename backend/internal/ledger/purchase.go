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

// HandlePurchase books a purchase, its refund, and money that enters wallets
// from invites and gift cards:
//
//	membership_sold     Dr gateway or the customer's wallet, Cr membership fees, Cr GST collected
//	membership_refund   the same the other way round
//	referral_credit     Dr invite rewards, Cr the customer's wallet
//	gift_card_sold      Dr gateway, Cr gift cards not used yet
//	gift_card_refund    the same the other way round
//	gift_card_redeemed  Dr gift cards not used yet, Cr the wallet of whoever used it
//	gift_card_expired   Dr gift cards not used yet, Cr gift cards that expired
//
// A membership's whole price counts as earned on the day it is paid; an
// accountant may spread it over the period at year end. No GST is booked on a
// gift card: it is charged on the food the card pays for.
func (s *Service) HandlePurchase(ctx context.Context, e PurchaseEvent) error {
	if e.Event == "ending" {
		return nil // a reminder: no money moved
	}
	if e.ID == uuid.Nil || e.CustomerID == uuid.Nil || e.AmountPaise <= 0 || (e.Method != "wallet" && e.Method != "online") {
		return fmt.Errorf("%w: purchase %s", ErrBadEvent, e.ID)
	}
	kind, note, lines := "", "", []Line(nil)
	amount, wallet := e.AmountPaise, accWallet(e.CustomerID)
	paidFrom, refundTo := accGateway, accGateway
	if e.Method == "wallet" {
		paidFrom = wallet
	}
	if e.RefundTo == "wallet" {
		refundTo = wallet
	}
	net, gst := withoutGST(amount)
	switch e.Kind + " " + e.Event {
	case "membership paid":
		kind, note, lines = KindMembershipSold, e.Name+" membership", []Line{dr(paidFrom, amount), cr(accMemberFees, net), cr(accGST, gst)}
	case "membership refunded":
		kind, note, lines = KindMembershipRefund, "Refund of "+e.Name+" membership", []Line{dr(accMemberFees, net), dr(accGST, gst), cr(refundTo, amount)}
	case "referral joined":
		kind, note, lines = KindReferralCredit, "Joined with an invite", []Line{dr(accReferrals, amount), cr(wallet, amount)}
	case "referral invited":
		kind, note, lines = KindReferralCredit, "Invited a friend who ordered", []Line{dr(accReferrals, amount), cr(wallet, amount)}
	case "gift_card paid":
		kind, note, lines = KindGiftCardSold, "Gift card", []Line{dr(accGateway, amount), cr(accGiftCards, amount)}
	case "gift_card refunded":
		kind, note, lines = KindGiftCardRefund, "Gift card taken back", []Line{dr(accGiftCards, amount), cr(accGateway, amount)}
	case "gift_card redeemed":
		kind, note, lines = KindGiftCardRedeemed, "Gift card added to a wallet", []Line{dr(accGiftCards, amount), cr(wallet, amount)}
	case "gift_card expired":
		kind, note, lines = KindGiftCardExpired, "Gift card expired unused", []Line{dr(accGiftCards, amount), cr(accGiftCardExpired, amount)}
	default:
		return fmt.Errorf("%w: purchase %s %s %s", ErrBadEvent, e.ID, e.Kind, e.Event)
	}
	_, err := s.Post(ctx, kind, e.ID, note, lines)
	return err
}
