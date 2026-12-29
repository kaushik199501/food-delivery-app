package ledger

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestWithoutGST(t *testing.T) {
	for _, paise := range []int64{1, 100, 14900, 34900, 99999} {
		net, gst := withoutGST(paise)
		if net+gst != paise || gst < 0 || pct(net, 1800)-gst > 1 || gst-pct(net, 1800) > 1 {
			t.Fatalf("%d: net %d gst %d", paise, net, gst)
		}
	}
	if net, gst := withoutGST(11800); net != 10000 || gst != 1800 {
		t.Fatalf("₹118: %d + %d", net, gst)
	}
}

// #40: memberships sold and refunded, and what members' orders cost us.
func TestMembershipBooks(t *testing.T) {
	s, trips, pool := setup(t)
	ctx := context.Background()
	send := func(e PurchaseEvent) {
		t.Helper()
		b, _ := json.Marshal(e)
		for range 2 { // replays book once
			if err := s.HandleMessage(ctx, TopicPurchase, b); err != nil {
				t.Fatal(err)
			}
		}
	}
	customer := uuid.New()
	online := PurchaseEvent{Event: "paid", Kind: "membership", ID: uuid.New(), CustomerID: customer, AmountPaise: 11800, Method: "online", Name: "Plus"}
	send(online)
	wallet := online
	wallet.ID, wallet.Method = uuid.New(), "wallet"
	send(wallet)
	if fees, gst := balance(t, s, accMemberFees.Code), balance(t, s, accGST.Code); fees != -20000 && fees != 20000 || gst != 3600 && gst != -3600 {
		t.Fatalf("fees %d gst %d", fees, gst)
	}
	online.Event, online.RefundTo = "refunded", "source"
	wallet.Event, wallet.RefundTo = "refunded", "wallet"
	send(online)
	send(wallet)
	for _, a := range []Account{accMemberFees, accGST, accGateway, accWallet(customer)} {
		if got := balance(t, s, a.Code); got != 0 {
			t.Fatalf("%s after refunds: %d", a.Code, got)
		}
	}
	online.Event = "ending"
	send(online)

	e := order("cod", trips.rider)
	e.Status = "delivered"
	e.DiscountPaise, e.MemberSavingPaise = 12500, 2500
	e.TotalPaise -= 12500
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accMemberBenefits.Code); got != 2500 {
		t.Fatalf("member benefits %d", got)
	}
	if got := balance(t, s, accDiscounts.Code); got != 10000 {
		t.Fatalf("other discounts %d", got)
	}
	send(PurchaseEvent{Event: "paid", Kind: "membership", ID: uuid.New(), CustomerID: customer, Method: "cash", AmountPaise: 100})
	var parked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.rejected_events WHERE topic = $1`, TopicPurchase).Scan(&parked); err != nil || parked < 1 {
		t.Fatalf("parked %d %v", parked, err)
	}
	trial(t, s)
}
