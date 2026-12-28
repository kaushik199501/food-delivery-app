package dispatch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func wantCodeErr(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestLiveMapAndReassign(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := f.online(t, 300)
	b := f.online(t, 600)
	order := accepted(uuid.New())
	if err := f.svc.HandleOrderEvent(ctx, order); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Accept(ctx, a, order.OrderID); err != nil {
		t.Fatal(err)
	}

	live, err := f.svc.LiveMap(ctx)
	if err != nil || len(live.Riders) != 2 || len(live.Jobs) != 1 {
		t.Fatalf("live: %+v %v", live, err)
	}
	for _, r := range live.Riders {
		if r.Name != "Test Rider" || (r.RiderID == a) != (r.BusyOrderID != nil) {
			t.Fatalf("rider %+v", r)
		}
	}
	if j := live.Jobs[0]; j.Status != "assigned" || j.RiderID == nil || *j.RiderID != a || j.PickedUp {
		t.Fatalf("job %+v", j)
	}

	wantCodeErr(t, f.svc.Reassign(ctx, order.OrderID, " "), "invalid_request")
	if err := f.svc.Reassign(ctx, order.OrderID, "rider's scooter broke down"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.orders.assigned[order.OrderID]; ok {
		t.Fatal("orders still has the old rider")
	}
	if st, _ := f.svc.fleet.State(ctx, a); st.BusyOrderID != nil {
		t.Fatal("old rider still busy")
	}
	wantCodeErr(t, f.svc.Reassign(ctx, order.OrderID, "again"), "not_assigned")
	if err := f.svc.DueRounds(ctx); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, b); !slices.Contains(got, order.OrderID) {
		t.Fatalf("b not offered: %v", got)
	}
	if got := offerIDs(t, f.svc, a); len(got) != 0 {
		t.Fatalf("the old rider was offered it again: %v", got)
	}
	if _, err := f.svc.Accept(ctx, b, order.OrderID); err != nil {
		t.Fatal(err)
	}
	// Once the food is picked up it stays with the rider.
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch.jobs SET picked_up_at = now() WHERE order_id = $1`, order.OrderID); err != nil {
		t.Fatal(err)
	}
	wantCodeErr(t, f.svc.Reassign(ctx, order.OrderID, "late"), "picked_up")
}
