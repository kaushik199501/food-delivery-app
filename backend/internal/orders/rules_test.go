package orders

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
)

func TestSettle(t *testing.T) {
	g := DefaultSafeguards()
	paid := ordersdb.OrdersOrder{PaymentStatus: "paid", TotalPaise: 70000, ItemsTotalPaise: 60000, RestaurantDiscountPaise: 10000}
	cod := paid
	cod.PaymentStatus = "pending"
	cases := []struct {
		name    string
		o       ordersdb.OrdersOrder
		fault   string
		started bool
		want    Settlement
	}{
		{"customer before kitchen", paid, FaultCustomer, false, Settlement{Fault: FaultCustomer, RefundPaise: 70000}},
		{"customer after kitchen", paid, FaultCustomer, true, Settlement{Fault: FaultCustomer, RestaurantCompensated: true}},
		{"restaurant rejects", paid, FaultRestaurant, false, Settlement{Fault: FaultRestaurant, RefundPaise: 70000}},
		{"restaurant cancels after accepting", paid, FaultRestaurant, true, Settlement{Fault: FaultRestaurant, RefundPaise: 70000, RestaurantPenaltyPaise: 5000}},
		{"rider", paid, FaultRider, true, Settlement{Fault: FaultRider, RefundPaise: 70000, RestaurantCompensated: true}},
		{"platform before kitchen", paid, FaultPlatform, false, Settlement{Fault: FaultPlatform, RefundPaise: 70000}},
		{"cash order, nothing to refund", cod, FaultPlatform, true, Settlement{Fault: FaultPlatform, RestaurantCompensated: true}},
	}
	for _, c := range cases {
		if got := Settle(c.o, c.fault, c.started, g); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestCustomerCanCancel(t *testing.T) {
	g := DefaultSafeguards() // 60 s
	placed := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	o := ordersdb.OrdersOrder{Status: StatusPlaced, PlacedAt: placed}
	if !customerCanCancel(o, g, placed.Add(time.Hour)) {
		t.Fatal("a placed order can always be cancelled")
	}
	o.Status = StatusAccepted
	if !customerCanCancel(o, g, placed.Add(59*time.Second)) {
		t.Fatal("accepted within the free-cancel time")
	}
	if customerCanCancel(o, g, placed.Add(61*time.Second)) {
		t.Fatal("accepted after the free-cancel time")
	}
	o.Status = StatusReady
	if customerCanCancel(o, g, placed.Add(time.Second)) {
		t.Fatal("ready orders can't be cancelled by the customer")
	}
}

func TestArriveBy(t *testing.T) {
	placed := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	o := ordersdb.OrdersOrder{Status: StatusPlaced, PlacedAt: placed, EtaMinutes: 38, TravelMinutes: 13}
	if got := arriveBy(o); got == nil || !got.Equal(placed.Add(38*time.Minute)) {
		t.Fatalf("placed: %v", got)
	}
	// The restaurant accepted 4 minutes later and said 30 minutes.
	acc := placed.Add(4 * time.Minute)
	o.Status, o.AcceptedAt, o.PrepTimeMinutes = StatusAccepted, &acc, pgtype.Int4{Int32: 30, Valid: true}
	if got := arriveBy(o); !got.Equal(acc.Add(43 * time.Minute)) {
		t.Fatalf("accepted: %v", got)
	}
	o.Status = StatusDelivered
	if arriveBy(o) != nil {
		t.Fatal("no promise for a finished order")
	}
	o.Status, o.EtaMinutes = StatusPlaced, 0
	if arriveBy(o) != nil {
		t.Fatal("orders from before #23 have no promise")
	}
}

func TestSafeguardsValidate(t *testing.T) {
	if err := DefaultSafeguards().Validate(); err != nil {
		t.Fatal(err)
	}
	g := DefaultSafeguards()
	g.RestaurantFaultPenaltyPct = 80
	if g.Validate() == nil {
		t.Fatal("80% penalty accepted")
	}
}

func TestRefundUseAllows(t *testing.T) {
	u := RefundUse{Count: 2, Paise: 60000, LimitCount: 3, LimitPaise: 100000}
	if !u.AllowsAutoRefund(40000) {
		t.Fatal("exactly at the limit should pass")
	}
	if u.AllowsAutoRefund(40001) {
		t.Fatal("over the amount")
	}
	u.Count = 3
	if u.AllowsAutoRefund(1) {
		t.Fatal("over the count")
	}
}
