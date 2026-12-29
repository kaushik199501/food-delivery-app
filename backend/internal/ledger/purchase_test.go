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

// #41 and #42: invite rewards and gift cards end up in wallets or as income.
func TestReferralAndGiftCardBooks(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	buyer, friend := uuid.New(), uuid.New()
	send := func(kind, event string, id, customer uuid.UUID, paise int64) {
		t.Helper()
		b, _ := json.Marshal(PurchaseEvent{Event: event, Kind: kind, ID: id, CustomerID: customer, AmountPaise: paise, Method: "online", RefundTo: "source"})
		for range 2 {
			if err := s.HandleMessage(ctx, TopicPurchase, b); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(a Account, paise int64) {
		t.Helper()
		if got := balance(t, s, a.Code); got != paise && got != -paise {
			t.Fatalf("%s: %d, want %d", a.Code, got, paise)
		}
	}
	send("referral", "joined", uuid.New(), friend, 7500)
	send("referral", "invited", uuid.New(), buyer, 5000)
	want(accReferrals, 12500)
	want(accWallet(buyer), 5000)

	used, back, old := uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{used, back, old} {
		send("gift_card", "paid", id, buyer, 50000)
	}
	want(accGiftCards, 150000)
	send("gift_card", "redeemed", used, friend, 50000)
	send("gift_card", "refunded", back, buyer, 50000)
	send("gift_card", "expired", old, buyer, 50000)
	want(accGiftCards, 0)
	want(accWallet(friend), 57500)
	want(accGiftCardExpired, 50000)
	want(accGateway, 100000)
	trial(t, s)
}

// #43: money for a party is held until the party starts, ends or falls through.
func TestPartyBooks(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	customer, restaurant := uuid.New(), uuid.New()
	send := func(id uuid.UUID, event, method, to string, paise int64) {
		t.Helper()
		b, _ := json.Marshal(PurchaseEvent{Event: event, Kind: "party", ID: id, CustomerID: customer, AmountPaise: paise, Method: method, RefundTo: to,
			Name: "Nawabi Handi", Code: "ABC-DEF", RestaurantID: restaurant})
		for range 2 {
			if err := s.HandleMessage(ctx, TopicPurchase, b); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(a Account, want int64) {
		t.Helper()
		if got := balance(t, s, a.Code); got != want && got != -want {
			t.Fatalf("%s: %d, want %d", a.Code, got, want)
		}
	}
	good, late := uuid.New(), uuid.New()
	send(good, "quoted", "", "", 100000)
	send(good, "deposit", "online", "", 25000)
	send(good, "balance", "online", "", 75000)
	send(late, "deposit", "online", "", 100000)
	check(accParties, 200000)
	send(good, "started", "", "", 100000)
	check(accPrepaid(customer), 100000)
	send(late, "deposit_refunded", "online", "wallet", 75000)
	send(late, "kept", "", "", 25000)
	check(accParties, 0)
	check(accWallet(customer), 75000)
	check(accRestaurant(restaurant), 25000)
}
