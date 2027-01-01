package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestAutoRejectAndPause(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `DELETE FROM orders.settings WHERE key = 'restaurant_ops'`); err != nil {
		t.Fatal(err)
	}
	cid, _ := f.customer.UserID()
	admin := claims("admin", auth.Role{Name: auth.RoleAdmin})
	adminID, _ := admin.UserID()
	place := func(ago time.Duration) *OrderView {
		t.Helper()
		o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET placed_at = now() - $2::interval WHERE id = $1`, o.ID, ago.String()); err != nil {
			t.Fatal(err)
		}
		return o
	}
	ownerOps := func() OpsStatus {
		t.Helper()
		st, err := f.svc.RestaurantOps(ctx, f.owner, f.restaurant)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	myAlerts := func() []RestaurantAlert {
		t.Helper()
		all, err := f.svc.OpenAlerts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []RestaurantAlert
		for _, a := range all {
			if a.RestaurantID == f.restaurant {
				out = append(out, a)
			}
		}
		return out
	}

	// A new order and an answered one are left alone; a 10-minute-old one is rejected.
	fresh := place(time.Minute)
	answered := place(20 * time.Minute)
	if _, err := f.svc.Transition(ctx, f.owner, answered.ID, Change{To: StatusAccepted, PrepMinutes: 15}); err != nil {
		t.Fatal(err)
	}
	late := place(10 * time.Minute)
	n, err := f.svc.RejectUnanswered(ctx)
	if err != nil || n != 1 {
		t.Fatalf("rejected %d %v", n, err)
	}
	v, _ := f.svc.view(ctx, late.ID, ActorCustomer)
	if v.Status != StatusRejected || v.CancelReason != ReasonNoResponse || v.Fault != FaultRestaurant {
		t.Fatalf("late order: %+v", v)
	}
	if v, _ := f.svc.view(ctx, fresh.ID, ActorCustomer); v.Status != StatusPlaced {
		t.Fatalf("fresh order %s", v.Status)
	}
	if st := ownerOps(); st.Misses != 1 || st.AcceptMinutes != 8 || st.PausedByOps || len(myAlerts()) != 0 {
		t.Fatalf("after 1 miss: %+v", st)
	}

	// A backlog swept long after (the service was down) is rejected but
	// isn't counted against the kitchen.
	place(3 * time.Hour)
	if n, err := f.svc.RejectUnanswered(ctx); err != nil || n != 1 {
		t.Fatalf("backlog %d %v", n, err)
	}
	if st := ownerOps(); st.Misses != 1 {
		t.Fatalf("backlog counted: %+v", st)
	}

	// The second miss alerts ops; the third pauses the restaurant.
	place(9 * time.Minute)
	if _, err := f.svc.RejectUnanswered(ctx); err != nil {
		t.Fatal(err)
	}
	if a := myAlerts(); len(a) != 1 || a[0].Kind != "missed" || a[0].Misses != 2 || a[0].RestaurantName == "" {
		t.Fatalf("alert: %+v", a)
	}
	place(9 * time.Minute)
	if _, err := f.svc.RejectUnanswered(ctx); err != nil {
		t.Fatal(err)
	}
	a := myAlerts()
	if len(a) != 2 || a[0].Kind != "paused" || a[0].Misses != 3 {
		t.Fatalf("pause: %+v", a)
	}
	if st := ownerOps(); st.Misses != 3 || !st.PausedByOps {
		t.Fatalf("after 3 misses: %+v", st)
	}
	if n := outboxCount(t, f, ctx, TopicMissed); n != 2 {
		t.Fatalf("missed events %d", n)
	}

	// Ops handles both; another kitchen can't see this one.
	for _, x := range a {
		if err := f.svc.ResolveAlert(ctx, x.ID, adminID); err != nil {
			t.Fatal(err)
		}
	}
	wantErr(t, f.svc.ResolveAlert(ctx, a[0].ID, adminID), "not_found")
	if st := ownerOps(); st.PausedByOps {
		t.Fatal("still paused by ops")
	}
	_, err = f.svc.RestaurantOps(ctx, f.other, f.restaurant)
	wantErr(t, err, "not_found")

	// Rules: turned off, nothing is rejected.
	_, err = f.svc.SetOpsRules(ctx, OpsRules{AcceptMinutes: 8, AlertAfter: 3, PauseAfter: 2, WindowHours: 24}, adminID)
	wantErr(t, err, "invalid_request")
	if _, err := f.svc.SetOpsRules(ctx, OpsRules{AcceptMinutes: 0, AlertAfter: 2, PauseAfter: 0, WindowHours: 24}, adminID); err != nil {
		t.Fatal(err)
	}
	place(30 * time.Minute)
	if n, err := f.svc.RejectUnanswered(ctx); err != nil || n != 0 {
		t.Fatalf("off: %d %v", n, err)
	}
}

func TestSalesDashboard(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.delivered(t, ctx)
	f.delivered(t, ctx)
	cid, _ := f.customer.UserID()
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Transition(ctx, f.owner, o.ID, Change{To: StatusRejected, Reason: "out of rice"}); err != nil {
		t.Fatal(err)
	}
	s, err := f.svc.SalesFor(ctx, f.owner, f.restaurant, 7, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	today := s.Days[len(s.Days)-1]
	if len(s.Days) != 7 || today.Delivered != 2 || today.Rejected != 1 || s.Orders != 2 || s.Rejected != 1 || len(s.Hours) != 24 {
		t.Fatalf("sales: %+v", s)
	}
	if s.SalesPaise <= 0 || s.AvgOrderPaise != s.SalesPaise/2 || s.RejectionRate < 0.33 || s.RejectionRate > 0.34 || len(s.TopDishes) == 0 || s.TopDishes[0].Quantity < 2 {
		t.Fatalf("totals: %+v", s)
	}
	h := 0
	for _, n := range s.Hours {
		h += n
	}
	if h != 2 {
		t.Fatalf("hours %v", s.Hours)
	}
	// The combined page: a manager of two outlets sees both, a cook none.
	quiet := uuid.New()
	boss := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRestaurantManager, Scope: &f.restaurant}, {Name: auth.RoleRestaurantOwner, Scope: &quiet}}}
	all, err := f.svc.SalesAcross(ctx, boss, 7, time.Now())
	if err != nil || all.Orders != 2 || all.SalesPaise != s.SalesPaise || len(all.Days) != 7 || all.Days[6].Delivered != 2 ||
		len(all.Outlets) != 2 || all.Outlets[0].RestaurantID != f.restaurant || all.Outlets[0].Rejected != 1 || all.Outlets[1].Orders != 0 {
		t.Fatalf("combined: %+v %v", all, err)
	}
	cook := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRestaurantStaff, Scope: &f.restaurant}}}
	_, err = f.svc.SalesAcross(ctx, cook, 7, time.Now())
	wantErr(t, err, "forbidden")
	_, err = f.svc.SalesFor(ctx, cook, f.restaurant, 7, time.Now())
	wantErr(t, err, "not_found")
	_, err = f.svc.SalesFor(ctx, f.other, f.restaurant, 7, time.Now())
	wantErr(t, err, "not_found")
	_, err = f.svc.SalesFor(ctx, f.owner, f.restaurant, 0, time.Now())
	wantErr(t, err, "invalid_request")
}
