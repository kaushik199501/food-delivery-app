package ledger

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// #24: deposits and bonuses from dispatch, and trip pay when nobody opened the door.
func TestRiderMoney(t *testing.T) {
	s, trips, pool := setup(t)
	ctx := context.Background()
	e := order("cod", trips.rider)
	e.Status = "delivered"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}

	dep := MoneyEvent{Kind: "cash_deposit", Ref: uuid.New(), RiderID: trips.rider, AmountPaise: 50000, Memo: "Cash deposit (hub)"}
	b, _ := json.Marshal(dep)
	for range 2 { // replayed message books once
		if err := s.HandleMessage(ctx, TopicRiderMoney, b); err != nil {
			t.Fatal(err)
		}
	}
	bonus, _ := json.Marshal(MoneyEvent{Kind: "incentive", Ref: uuid.New(), RiderID: trips.rider, AmountPaise: 7500, Memo: "Bonus"})
	if err := s.HandleMessage(ctx, TopicRiderMoney, bonus); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.Rider(ctx, trips.rider)
	if rs.CashInHandPaise != 60140-50000 || rs.EarnedPaise != 3200+2000+7500 {
		t.Fatalf("after deposit and bonus: %+v", rs)
	}
	if got := balance(t, s, accCashDeposits.Code); got != 50000 {
		t.Fatalf("cash deposits account %d", got)
	}

	// A bad money event is parked, not retried.
	if err := s.HandleMessage(ctx, TopicRiderMoney, []byte(`{"kind":"incentive"}`)); err != nil {
		t.Fatal(err)
	}
	var parked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.rejected_events WHERE topic = $1`, TopicRiderMoney).Scan(&parked); err != nil || parked != 1 {
		t.Fatalf("parked %d %v", parked, err)
	}

	// Prepaid order, customer never came to the door: no refund, the
	// restaurant is paid for the food and the rider for the trip.
	u := order("online", trips.rider)
	u.Status = "placed"
	if err := s.HandleOrderEvent(ctx, u); err != nil {
		t.Fatal(err)
	}
	u.Status, u.Fault, u.RestaurantCompensated, u.CancelReason = "cancelled", "customer", true, "customer_unreachable"
	if err := s.HandleOrderEvent(ctx, u); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accCancellationFees.Code); got != u.TotalPaise {
		t.Fatalf("kept %d, want the whole %d", got, u.TotalPaise)
	}
	rs2, _ := s.Rider(ctx, trips.rider)
	if rs2.EarnedPaise != rs.EarnedPaise+3200 {
		t.Fatalf("rider should be paid for the trip: %d → %d", rs.EarnedPaise, rs2.EarnedPaise)
	}
	trial(t, s)
}
