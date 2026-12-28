package ledger

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// #27: a complaint refund, the restaurant's share of it, and the charge
// given back after a dispute. Replayed messages book once.
func TestComplaintBooking(t *testing.T) {
	s, trips, pool := setup(t)
	ctx := context.Background()
	e := order("cod", trips.rider)
	e.Status = "delivered"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	restaurant := balance(t, s, accRestaurant(e.RestaurantID).Code)

	ev := TicketEvent{Action: "resolved", OrderID: e.OrderID, Code: e.Code, CustomerID: e.CustomerID, RestaurantID: e.RestaurantID,
		RefundPaise: 26000, RefundTo: "wallet", RestaurantChargePaise: 26000, At: time.Now()}
	b, _ := json.Marshal(ev)
	for range 2 {
		if err := s.HandleMessage(ctx, TopicTicket, b); err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, s, accSupportRefunds.Code); got != 26000 {
		t.Fatalf("support refunds %d", got)
	}
	if got := balance(t, s, accComplaintRecoveries.Code); got != 26000 {
		t.Fatalf("recoveries %d", got)
	}
	if got := balance(t, s, accRestaurant(e.RestaurantID).Code); got != restaurant-26000 {
		t.Fatalf("restaurant owed %d, was %d", got, restaurant)
	}
	var lines int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.restaurant_lines WHERE order_id = $1 AND kind = 'complaint'`, e.OrderID).Scan(&lines); err != nil || lines != 1 {
		t.Fatalf("statement lines %d %v", lines, err)
	}

	ev.Action = "charge_waived"
	b, _ = json.Marshal(ev)
	if err := s.HandleMessage(ctx, TopicTicket, b); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accRestaurant(e.RestaurantID).Code); got != restaurant {
		t.Fatalf("after waiver %d, want %d", got, restaurant)
	}

	// A charge bigger than the refund is parked, not booked.
	bad, _ := json.Marshal(TicketEvent{Action: "resolved", OrderID: e.OrderID, RefundPaise: 100, RestaurantChargePaise: 200})
	if err := s.HandleMessage(ctx, TopicTicket, bad); err != nil {
		t.Fatal(err)
	}
	var parked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.rejected_events WHERE topic = $1`, TopicTicket).Scan(&parked); err != nil || parked != 1 {
		t.Fatalf("parked %d %v", parked, err)
	}
	trial(t, s)
}

// #28: a tip after delivery is all the rider's, booked once.
func TestAfterDeliveryTip(t *testing.T) {
	s, trips, pool := setup(t)
	ctx := context.Background()
	e := order("cod", trips.rider)
	e.Status = "delivered"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Rider(ctx, trips.rider)
	b, _ := json.Marshal(TipEvent{OrderID: e.OrderID, Code: e.Code, CustomerID: e.CustomerID, RiderID: trips.rider, AmountPaise: 3000, Method: "wallet", At: time.Now()})
	for range 2 {
		if err := s.HandleMessage(ctx, TopicTip, b); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := s.Rider(ctx, trips.rider)
	if after.EarnedPaise != before.EarnedPaise+3000 {
		t.Fatalf("rider earned %d → %d", before.EarnedPaise, after.EarnedPaise)
	}
	bad, _ := json.Marshal(TipEvent{OrderID: e.OrderID, RiderID: trips.rider, AmountPaise: 100, Method: "cash"})
	if err := s.HandleMessage(ctx, TopicTip, bad); err != nil {
		t.Fatal(err)
	}
	var parked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.rejected_events WHERE topic = $1`, TopicTip).Scan(&parked); err != nil || parked != 1 {
		t.Fatalf("parked %d %v", parked, err)
	}
	trial(t, s)
}
