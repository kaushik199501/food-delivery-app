package dispatch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
)

type fakePeople map[uuid.UUID]people.Person

func (f fakePeople) Look(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]people.Person, error) {
	return f, nil
}

func (f fakePeople) SetBlocked(_ context.Context, id uuid.UUID, blocked bool) error {
	p := f[id]
	p.Status = "active"
	if blocked {
		p.Status = "disabled"
	}
	f[id] = p
	return nil
}

func TestFalsePositions(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	who := fakePeople{}
	f.svc.SetPeople(who)
	rider := f.online(t, 100)
	who[rider] = people.Person{ID: rider, Phone: "+919830000001", Status: "active"}
	queue := func(status string) []RiderRisk {
		t.Helper()
		got, _, err := f.svc.RiskCases(ctx, status, httpx.Page{Limit: 25})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	step := func(d time.Duration) { *f.clock = f.clock.Add(d) }

	// Ordinary riding (2 km in 5 minutes) and GPS noise (300 m in a second) are fine.
	step(5 * time.Minute)
	for _, m := range []float64{2100, 2400} {
		if _, err := f.svc.GoOnline(ctx, rider, pLat+m/111000, pLng); err != nil {
			t.Fatal(err)
		}
		step(time.Second)
	}
	var cases int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM dispatch.risk_cases`).Scan(&cases); err != nil || cases != 0 {
		t.Fatalf("flagged for riding: %d %v", cases, err)
	}

	// 5 km in 15 seconds is let through, and counted.
	step(15 * time.Second)
	if _, err := f.svc.GoOnline(ctx, rider, pLat+7400.0/111000, pLng); err != nil {
		t.Fatal(err)
	}
	if got := queue("open"); len(got) != 0 {
		t.Fatalf("one jump isn't enough: %+v", got)
	}
	// A fake GPS app is refused, and its position isn't used.
	for range 2 {
		var e *Error
		if _, err := f.svc.Report(ctx, rider, pLat, pLng, true); !errors.As(err, &e) || e.Code != "fake_location" {
			t.Fatalf("fake GPS: %v", err)
		}
	}
	if lat, _, _, _ := f.svc.fleet.Position(ctx, rider); lat < pLat+7000.0/111000 {
		t.Fatalf("moved to a fake place: %f", lat)
	}
	got := queue("open")
	if len(got) != 1 || got[0].Mocked != 2 || got[0].Jumps != 1 || got[0].WorstKmh < 1000 || got[0].Phone == "" || got[0].Blocked {
		t.Fatalf("queue: %+v", got)
	}

	// Ops blocks the rider: offline at once.
	if err := f.svc.SetRiderBlocked(ctx, rider, true); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.svc.fleet.State(ctx, rider); st.Online || !queue("open")[0].Blocked {
		t.Fatal("still working")
	}
	if err := f.svc.SetRiderBlocked(ctx, uuid.New(), true); err == nil {
		t.Fatal("blocked someone who isn't a rider")
	}
	by := uuid.New()
	if err := f.svc.CloseRisk(ctx, got[0].ID, "Spoke to them", by); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CloseRisk(ctx, got[0].ID, "", by); err == nil {
		t.Fatal("closed twice")
	}
	if len(queue("open")) != 0 || len(queue("closed")) != 1 {
		t.Fatal("not moved to closed")
	}
	// New signs open a new case.
	if err := f.svc.SetRiderBlocked(ctx, rider, false); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_, _ = f.svc.Report(ctx, rider, pLat, pLng, true)
	}
	if got := queue("open"); len(got) != 1 || got[0].Mocked != 3 || got[0].Blocked {
		t.Fatalf("new case: %+v", got)
	}
}
