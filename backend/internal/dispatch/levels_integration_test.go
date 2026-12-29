package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// history writes finished trips with an accepted offer each, as if delivered at a time.
func (f *fixture) history(t *testing.T, rider uuid.UUID, trips int, stars int, at time.Time) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `
WITH j AS (
    INSERT INTO dispatch.jobs (order_id, order_code, customer_id, restaurant_id, pickup_lat, pickup_lng, drop_lat, drop_lng, trip_m, payout_paise, status, rider_id, finished_at, stars)
    SELECT gen_random_uuid(), 'H' || n, gen_random_uuid(), gen_random_uuid(), 22.5, 88.3, 22.5, 88.3, 1000, 4000, 'delivered', $1, $4, $3 FROM generate_series(1, $2) n
    RETURNING order_id)
INSERT INTO dispatch.offers (order_id, rider_id, round, pickup_m, status, offered_at, expires_at) SELECT order_id, $1, 1, 500, 'accepted', $4, $4 FROM j`,
		rider, trips, stars, at); err != nil {
		t.Fatal(err)
	}
}

func TestLevels(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	by := uuid.New()
	// A Wednesday at noon in India, next week, so reviews are easy to place.
	n := time.Now().In(ist)
	*f.clock = time.Date(n.Year(), n.Month(), n.Day()+7+(3-int(n.Weekday())), 12, 0, 0, 0, ist)
	rules := DefaultLevelRules()
	rules.SilverTrips, rules.GoldTrips = 3, 12
	if err := f.svc.SetLevelRules(ctx, rules, by); err != nil {
		t.Fatal(err)
	}
	rules.GoldRating = 3
	var e *Error
	if err := f.svc.SetLevelRules(ctx, rules, by); !errors.As(err, &e) || e.Code != "invalid_request" {
		t.Fatalf("gold easier than silver: %v", err)
	}
	review := func() {
		t.Helper()
		if err := f.svc.ReviewLevels(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a, other := uuid.New(), uuid.New()
	f.verified(t, a)
	f.verified(t, other)
	level := func() RiderLevel {
		t.Helper()
		l, err := f.svc.LevelFor(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return *l
	}

	if l := level(); l.Level != LevelBronze || l.Stats.Trips != 0 || l.Stats.AcceptancePct != nil || l.Silver.Trips != 3 {
		t.Fatalf("new rider: %+v", l)
	}
	f.history(t, a, 12, 5, f.clock.AddDate(0, 0, -10))
	f.history(t, a, 50, 1, f.clock.AddDate(0, 0, -29)) // too old to count
	review()
	review() // told once
	if l := level(); l.Level != LevelGold || l.Heading != LevelGold || l.Stats.Trips != 12 || *l.Stats.Rating != 5 || *l.Stats.AcceptancePct != 100 {
		t.Fatalf("gold: %+v", l)
	}
	if m := f.news(t, TopicLevel); len(m) != 1 || m[0]["level"] != "gold" || m[0]["up"] != true || m[0]["rider_id"] != a.String() {
		t.Fatalf("level news: %v", m)
	}

	// Gold books two days sooner and earns 20% more on a daily bonus.
	early := f.clock.AddDate(0, 0, 8)
	if _, err := f.svc.CreateShifts(ctx, ShiftInput{Date: early.Format(time.DateOnly), Start: "18:00", End: "22:00", Days: 1, Seats: 5}, by); err != nil {
		t.Fatal(err)
	}
	mine, err := f.svc.ShiftsFor(ctx, a)
	if err != nil || len(mine.Shifts) != 1 || !mine.Shifts[0].Early {
		t.Fatalf("early shift: %+v %v", mine, err)
	}
	if theirs, _ := f.svc.ShiftsFor(ctx, other); len(theirs.Shifts) != 0 {
		t.Fatalf("bronze sees it too: %+v", theirs)
	}
	if _, err := f.svc.BookShift(ctx, other, mine.Shifts[0].ID); !errors.Is(err, errShiftOver) {
		t.Fatalf("bronze books early: %v", err)
	}
	if _, err := f.svc.BookShift(ctx, a, mine.Shifts[0].ID); err != nil {
		t.Fatal(err)
	}
	today := f.clock.Format(time.DateOnly)
	if _, err := f.svc.SaveIncentive(ctx, nil, IncentiveInput{Title: "One trip", TripsTarget: 1, BonusPaise: 5000, StartsOn: today, EndsOn: today, Active: true}, by); err != nil {
		t.Fatal(err)
	}
	if in, _ := f.svc.TodayIncentives(ctx, a); len(in) != 1 || in[0].BonusPaise != 6000 || in[0].LevelExtraPaise != 1000 {
		t.Fatalf("bonus with level: %+v", in)
	}
	if in, _ := f.svc.TodayIncentives(ctx, other); in[0].BonusPaise != 5000 || in[0].LevelExtraPaise != 0 {
		t.Fatalf("bonus without: %+v", in)
	}

	// Five of twelve offers refused. The level stays until Monday, then drops.
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch.offers SET status = 'declined' WHERE ctid IN (SELECT ctid FROM dispatch.offers WHERE rider_id = $1 AND offered_at > $2 LIMIT 5)`,
		a, f.clock.AddDate(0, 0, -11)); err != nil {
		t.Fatal(err)
	}
	review()
	if l := level(); l.Level != LevelGold || l.Heading != LevelBronze || l.ReviewOn != f.clock.AddDate(0, 0, 5).Format(time.DateOnly) {
		t.Fatalf("before Monday: %+v", l)
	}
	*f.clock = f.clock.AddDate(0, 0, 5)
	review()
	if h, _ := f.svc.Home(ctx, a); h.Level != LevelBronze {
		t.Fatalf("after Monday: %+v", h)
	}
	if m := f.news(t, TopicLevel); len(m) != 2 || m[1]["up"] != false {
		t.Fatalf("level news: %v", m)
	}
	if rs, err := f.svc.AdminRiders(ctx, "", ""); err != nil || rs[0].Level != LevelBronze {
		t.Fatalf("admin list: %+v %v", rs, err)
	}
}

func TestStarsReachTheTrip(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	rider := uuid.New()
	f.history(t, rider, 5, 5, *f.clock)
	var order uuid.UUID
	if err := f.pool.QueryRow(ctx, `SELECT order_id FROM dispatch.jobs LIMIT 1`).Scan(&order); err != nil {
		t.Fatal(err)
	}
	send := func(m map[string]any) {
		t.Helper()
		b, _ := json.Marshal(m)
		if err := f.svc.HandleRated(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	send(map[string]any{"order_id": order, "rider_id": rider, "delivery_stars": 1})
	send(map[string]any{"order_id": order, "rider_id": uuid.New(), "delivery_stars": 5}) // not their trip
	send(map[string]any{"order_id": order, "rider_id": rider})                           // food only
	if l, err := f.svc.LevelFor(ctx, rider); err != nil || *l.Stats.Rating != 4.2 {
		t.Fatalf("rating: %+v %v", l, err)
	}
}
