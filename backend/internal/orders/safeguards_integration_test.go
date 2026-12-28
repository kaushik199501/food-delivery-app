package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestSafeguards(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	admin := claims("admin", auth.Role{Name: auth.RoleAdmin})
	paidOrder := func() *OrderView {
		t.Helper()
		o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "online", IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		f.checkout(t, o.ID, payments.MethodUPI, "pay")
		v, err := f.svc.CheckPayment(ctx, cid, o.ID)
		if err != nil || v.PaymentStatus != "paid" {
			t.Fatalf("pay: %+v %v", v, err)
		}
		return v
	}
	accept := func(id uuid.UUID) {
		t.Helper()
		if _, err := f.svc.Transition(ctx, f.owner, id, Change{To: StatusAccepted, PrepMinutes: 25}); err != nil {
			t.Fatal(err)
		}
	}
	age := func(id uuid.UUID, secs int) {
		t.Helper()
		if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET placed_at = now() - make_interval(secs => $2) WHERE id = $1`, id, secs); err != nil {
			t.Fatal(err)
		}
	}

	// ETA promise and the free-cancel time.
	o := paidOrder()
	if o.ArriveBy == nil || !o.CanCancel || o.CancelUntil != nil {
		t.Fatalf("placed view: arrive %v can %v until %v", o.ArriveBy, o.CanCancel, o.CancelUntil)
	}
	accept(o.ID)
	v, _ := f.svc.Get(ctx, f.customer, o.ID)
	if !v.CanCancel || v.CancelUntil == nil {
		t.Fatalf("just accepted: can %v until %v", v.CanCancel, v.CancelUntil)
	}
	if want := v.AcceptedAt.Add(25 * time.Minute); v.ArriveBy.Before(want) {
		t.Fatalf("arrive by %v ignores the 25 min prep", v.ArriveBy)
	}
	// Within the free-cancel time: full refund, nobody charged.
	c, err := f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "changed my mind"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Fault != FaultCustomer || c.RefundPaise != o.Bill.TotalPaise || c.PaymentStatus != "refunded" {
		t.Fatalf("free cancel: %+v", c)
	}

	// After it: the app can't cancel any more.
	o = paidOrder()
	accept(o.ID)
	age(o.ID, 120)
	if v, _ := f.svc.Get(ctx, f.customer, o.ID); v.CanCancel {
		t.Fatal("cancel offered after the free-cancel time")
	}
	_, err = f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "too slow"})
	wantErr(t, err, "kitchen_started")

	// An admin must say who caused it.
	_, err = f.svc.Transition(ctx, admin, o.ID, Change{To: StatusCancelled, Reason: "customer unreachable"})
	wantErr(t, err, "invalid_request")
	// Customer's fault after cooking: nothing refunded, restaurant paid for the food.
	c, err = f.svc.Transition(ctx, admin, o.ID, Change{To: StatusCancelled, Reason: "customer asked after cooking", Fault: FaultCustomer})
	if err != nil {
		t.Fatal(err)
	}
	if c.RefundPaise != 0 || c.PaymentStatus != "paid" || !c.RestaurantCompensated {
		t.Fatalf("customer fault after cooking: %+v", c)
	}

	// Restaurant's fault after accepting: full refund, 10% food penalty.
	o = paidOrder()
	accept(o.ID)
	c, err = f.svc.Transition(ctx, admin, o.ID, Change{To: StatusCancelled, Reason: "kitchen gas ran out", Fault: FaultRestaurant, RefundTo: payments.ToWallet})
	if err != nil {
		t.Fatal(err)
	}
	if c.RefundPaise != o.Bill.TotalPaise || c.RestaurantPenaltyPaise != o.Bill.ItemsTotalPaise/10 || c.RestaurantCompensated {
		t.Fatalf("restaurant fault: %+v", c)
	}
	// The restaurant sees its penalty; the customer doesn't see that line.
	if rv, _ := f.svc.Get(ctx, f.owner, o.ID); rv.RestaurantPenaltyPaise == 0 {
		t.Fatal("restaurant can't see its penalty")
	}
	if cv, _ := f.svc.Get(ctx, f.customer, o.ID); cv.RestaurantPenaltyPaise != 0 {
		t.Fatal("customer sees the restaurant penalty")
	}

	// A rejection is the restaurant's fault and refunds in full, no penalty.
	o = paidOrder()
	c, err = f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusRejected, Reason: "out of mutton"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Fault != FaultRestaurant || c.RefundPaise != o.Bill.TotalPaise || c.RestaurantPenaltyPaise != 0 {
		t.Fatalf("reject: %+v", c)
	}

	// Monthly refund use: three refunds so far this month.
	u, err := f.svc.RefundUse(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if u.Count != 3 || !u.Over || u.LimitCount != 3 {
		t.Fatalf("refund use: %+v", u)
	}

	// Rules are admin-editable and validated.
	g := f.svc.Safeguards(ctx)
	g.CancelGraceSeconds = 1000
	_, err = f.svc.SetSafeguards(ctx, g, uuid.New())
	wantErr(t, err, "invalid_request")
}

func TestQuoteDelays(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	q, err := f.svc.Quote(ctx, cid, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if q.Delays != nil {
		t.Fatalf("no delays expected: %+v", q.Delays)
	}
	base := q.EtaMinutes
	f.cat.pc.Restaurant.BusyMinutes = 15
	sv := &Serviceability{OpenNow: true, SameZone: true}
	sv.Zone.Status, sv.Zone.DelayMinutes, sv.Zone.DelayReason = "ok", 10, "rain"
	f.cat.pc.Serviceability = sv
	q, err = f.svc.Quote(ctx, cid, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if q.EtaMinutes != base+25 || q.Delays == nil || q.Delays.BusyMinutes != 15 || q.Delays.ZoneReason != "rain" {
		t.Fatalf("delayed quote: eta %d (was %d) %+v", q.EtaMinutes, base, q.Delays)
	}
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if got := o.ArriveBy.Sub(o.PlacedAt); got.Minutes() != float64(base+25) {
		t.Fatalf("promise %v, want %d min", got, base+25)
	}
}
