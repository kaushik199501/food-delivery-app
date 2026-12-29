package dispatch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

func TestPlanJoin(t *testing.T) {
	now := time.Now()
	at := func(m int) *time.Time { v := now.Add(time.Duration(m) * time.Minute); return &v }
	kitchen := uuid.New()
	// About 2.4 km north of the kitchen, and one 300 m further on.
	a := dispatchdb.DispatchJob{OrderID: uuid.New(), RestaurantID: kitchen, PickupLat: pLat, PickupLng: pLng, DropLat: dLat, DropLng: dLng,
		TripM: int32(geo.DistanceM(pLat, pLng, dLat, dLng)), PayoutPaise: 3900, ReadyBy: at(10), PromisedAt: at(25)}
	b := a
	b.OrderID, b.DropLat, b.ReadyBy, b.PromisedAt = uuid.New(), dLat+0.0027, at(12), at(28)
	pos, r := geo.Point{Lat: pLat + 0.003, Lng: pLng}, DefaultRules()

	p, ok := planJoin(now, pos, a, b, r)
	if !ok || !p.DropSecond || p.ExtraM < 250 || p.ExtraM > 350 || p.PayPaise != 1700 {
		t.Fatalf("same way: %+v %v", p, ok)
	}
	// Seen from the other side, the nearer door still comes first.
	if p, ok := planJoin(now, pos, b, a, r); !ok || p.DropSecond {
		t.Fatalf("reversed: %+v %v", p, ok)
	}
	for name, change := range map[string]func(a, b *dispatchdb.DispatchJob, r *Rules){
		"the second kitchen is slow": func(_, b *dispatchdb.DispatchJob, _ *Rules) { b.ReadyBy = at(20) },
		"the first is promised soon": func(a, _ *dispatchdb.DispatchJob, _ *Rules) { a.PromisedAt = at(18) },
		"no promise known":           func(_, b *dispatchdb.DispatchJob, _ *Rules) { b.PromisedAt = nil },
		"kitchens far apart":         func(_, b *dispatchdb.DispatchJob, _ *Rules) { b.PickupLat += 0.01 },
		"doors the other way":        func(_, b *dispatchdb.DispatchJob, _ *Rules) { b.DropLat, b.PromisedAt = pLat-0.03, at(90) },
		"turned off":                 func(_, _ *dispatchdb.DispatchJob, r *Rules) { r.Batching = false },
	} {
		x, y, rr := a, b, r
		change(&x, &y, &rr)
		if p, ok := planJoin(now, pos, x, y, rr); ok {
			t.Errorf("%s: should not join, got %+v", name, p)
		}
	}
	// Never more than the order pays alone.
	if got := r.AddedPayout(9000, 3000); got != 3000 {
		t.Fatalf("added payout %d", got)
	}
}

// sameWay is an order from the shared kitchen to a door metres past the first.
func sameWay(kitchen uuid.UUID, metres float64, now time.Time) OrderEvent {
	e := accepted(uuid.New())
	ready, by := now.Add(10*time.Minute), now.Add(30*time.Minute)
	e.RestaurantID, e.DeliveryLat, e.ReadyBy, e.ArriveBy = kitchen, dLat+metres/111000, &ready, &by
	return e
}

func (f *fixture) event(t *testing.T, e OrderEvent, status string, rider uuid.UUID) {
	t.Helper()
	e.Status = status
	if rider != uuid.Nil {
		e.RiderID = &rider
	}
	if err := f.svc.HandleOrderEvent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func TestTwoOrdersOneTrip(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	kitchen := uuid.New()
	rider := f.online(t, 200)
	a, b, c := sameWay(kitchen, 0, *f.clock), sameWay(kitchen, 300, *f.clock), sameWay(kitchen, 500, *f.clock)
	f.event(t, a, "accepted", uuid.Nil)
	full, err := f.svc.Accept(ctx, rider, a.OrderID)
	if err != nil {
		t.Fatal(err)
	}

	// Two more orders the same way: both are offered to add, at the extra's pay.
	f.event(t, b, "accepted", uuid.Nil)
	f.event(t, c, "accepted", uuid.Nil)
	offers, _ := f.svc.Offers(ctx, rider)
	if len(offers) != 2 || !offers[0].Added || !offers[1].Added || offers[1].PayoutPaise >= full.PayoutPaise {
		t.Fatalf("offers to add: %+v", offers)
	}
	pay := offers[1].PayoutPaise // newest first
	got, err := f.svc.Accept(ctx, rider, b.OrderID)
	if err != nil || got.PayoutPaise != pay || !got.Shared || f.orders.assigned[b.OrderID] != rider {
		t.Fatalf("add: %+v %v", got, err)
	}
	// Two is the most.
	if left := offerIDs(t, f.svc, rider); len(left) != 0 {
		t.Fatalf("still offered: %v", left)
	}
	if _, err := f.svc.Accept(ctx, rider, c.OrderID); !errors.Is(err, errOfferGone) {
		t.Fatalf("third order: %v", err)
	}

	trip, err := f.svc.CurrentTrip(ctx, rider)
	if err != nil || len(trip.Stops) != 4 || trip.PayoutPaise != full.PayoutPaise+pay {
		t.Fatalf("trip: %+v %v", trip, err)
	}
	if s := trip.Stops; s[0].Kind != "pickup" || s[2].OrderID != a.OrderID || s[3].OrderID != b.OrderID || s[3].Kind != "drop" {
		t.Fatalf("stops: %+v", s)
	}

	// Both customers follow the rider; the second knows there is a stop first.
	f.pub.topics, f.pub.msgs = nil, nil
	if _, err := f.svc.GoOnline(ctx, rider, pLat, pLng); err != nil {
		t.Fatal(err)
	}
	if len(f.pub.topics) != 2 {
		t.Fatalf("want 2 location messages, got %v", f.pub.msgs)
	}
	for e, first := range map[*OrderEvent]bool{&a: false, &b: true} {
		if p, err := f.svc.PositionFor(ctx, Viewer{CustomerID: e.CustomerID}, e.OrderID); err != nil || p.OtherStopFirst != first {
			t.Fatalf("position: %+v %v", p, err)
		}
	}

	// Delivering the first moves the rider on to the second, then sets them free.
	f.event(t, a, "picked_up", rider)
	f.event(t, b, "picked_up", rider)
	f.event(t, a, "delivered", rider)
	if h, _ := f.svc.Home(ctx, rider); h.BusyOrderID == nil || *h.BusyOrderID != b.OrderID {
		t.Fatalf("after the first drop: %+v", h)
	}
	if p, _ := f.svc.PositionFor(ctx, Viewer{CustomerID: b.CustomerID}, b.OrderID); p.OtherStopFirst {
		t.Fatal("the other stop is done")
	}
	f.event(t, b, "delivered", rider)
	h, _ := f.svc.Home(ctx, rider)
	if h.BusyOrderID != nil || h.TodayTrips != 2 || h.TodayPayoutPaise != full.PayoutPaise+pay {
		t.Fatalf("after both: %+v", h)
	}
}

func TestSharedTripFallsApart(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	start := func() (rider uuid.UUID, a, b OrderEvent, full int64) {
		t.Helper()
		rider = f.online(t, 200)
		kitchen := uuid.New()
		a, b = sameWay(kitchen, 0, *f.clock), sameWay(kitchen, 300, *f.clock)
		// Offered together: taking the first turns the second into an addition.
		f.event(t, a, "accepted", uuid.Nil)
		f.event(t, b, "accepted", uuid.Nil)
		offers, _ := f.svc.Offers(ctx, rider)
		if len(offers) != 2 || offers[0].Added || offers[1].Added {
			t.Fatalf("offers: %+v", offers)
		}
		full = offers[0].PayoutPaise
		if _, err := f.svc.Accept(ctx, rider, a.OrderID); err != nil {
			t.Fatal(err)
		}
		offers, _ = f.svc.Offers(ctx, rider)
		if len(offers) != 1 || !offers[0].Added || offers[0].PayoutPaise >= full {
			t.Fatalf("offer to add: %+v", offers)
		}
		return
	}

	t.Run("first order cancelled: the added one pays in full", func(t *testing.T) {
		rider, a, b, full := start()
		if _, err := f.svc.Accept(ctx, rider, b.OrderID); err != nil {
			t.Fatal(err)
		}
		f.event(t, a, "cancelled", rider)
		trip, _ := f.svc.CurrentTrip(ctx, rider)
		if trip.PayoutPaise != full || len(trip.Stops) != 2 {
			t.Fatalf("trip: %+v", trip)
		}
		f.event(t, b, "delivered", rider)
	})
	t.Run("cancelled while still deciding: an ordinary offer again", func(t *testing.T) {
		rider, a, b, full := start()
		f.event(t, a, "cancelled", rider)
		offers, _ := f.svc.Offers(ctx, rider)
		if len(offers) != 1 || offers[0].Added || offers[0].PayoutPaise != full {
			t.Fatalf("offers: %+v", offers)
		}
		f.event(t, b, "cancelled", uuid.Nil)
	})
	t.Run("ops moves the added order: the first goes on", func(t *testing.T) {
		rider, a, b, full := start()
		if _, err := f.svc.Accept(ctx, rider, b.OrderID); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.Reassign(ctx, b.OrderID, "too much to carry"); err != nil {
			t.Fatal(err)
		}
		job, _ := f.svc.q.GetJob(ctx, b.OrderID)
		h, _ := f.svc.Home(ctx, rider)
		if job.Status != "searching" || job.PayoutPaise != full || job.TripID.Valid || h.BusyOrderID == nil || *h.BusyOrderID != a.OrderID {
			t.Fatalf("job %+v home %+v", job, h)
		}
		f.event(t, a, "cancelled", rider)
		f.event(t, b, "cancelled", uuid.Nil)
	})
	t.Run("food already picked up: too late to add", func(t *testing.T) {
		rider, a, b, _ := start()
		f.event(t, a, "picked_up", rider)
		if _, err := f.svc.Accept(ctx, rider, b.OrderID); !errors.Is(err, errOfferGone) {
			t.Fatalf("want offer_gone, got %v", err)
		}
	})
	t.Run("orders refuses: nothing changes", func(t *testing.T) {
		rider, a, b, full := start()
		f.orders.fail = errOfferGone
		_, err := f.svc.Accept(ctx, rider, b.OrderID)
		f.orders.fail = nil
		first, _ := f.svc.q.GetJob(ctx, a.OrderID)
		job, _ := f.svc.q.GetJob(ctx, b.OrderID)
		if !errors.Is(err, errOfferGone) || first.TripID.Valid || job.Status != "searching" || job.PayoutPaise != full {
			t.Fatalf("%v first %+v job %+v", err, first, job)
		}
	})
}
