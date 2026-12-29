package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// inZone makes a verified rider who works in the zone.
func (f *fixture) inZone(t *testing.T, zone uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	f.verified(t, id)
	if _, err := f.svc.SetZone(context.Background(), id, &zone); err != nil {
		t.Fatal(err)
	}
	return id
}

// news reads the outbox messages on a topic.
func (f *fixture) news(t *testing.T, topic string) []map[string]any {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT payload FROM dispatch.outbox WHERE topic = $1 ORDER BY id`, topic)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var b []byte
		var m map[string]any
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(b, &m)
		out = append(out, m)
	}
	return out
}

func TestShifts(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	// Tomorrow at 10:00 India time, so the shifts below fall where we say.
	n := time.Now().In(ist)
	*f.clock = time.Date(n.Year(), n.Month(), n.Day()+1, 10, 0, 0, 0, ist)
	date := f.clock.Format(time.DateOnly)
	park, lake, by := uuid.New(), uuid.New(), uuid.New()

	open := func(in ShiftInput) {
		t.Helper()
		if _, err := f.svc.CreateShifts(ctx, in, by); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []ShiftInput{
		{Date: date, Start: "09:00", End: "12:00", Days: 1, Seats: 1},                         // already started
		{Date: date, Start: "18:00", End: "18:30", Days: 1, Seats: 1},                         // too short
		{Date: date, Start: "18:00", End: "22:00", Days: 1, Seats: 0},                         // nobody
		{Date: "tomorrow", Start: "18:00", End: "22:00", Days: 1, Seats: 1},                   // not a date
		{Date: date, Start: "18:00", End: "22:00", Days: 1, Seats: 1, BonusPaise: 200001},     // too much
		{Date: date, Start: "18:00", End: "22:00", Days: 15, Seats: 1, BonusPaise: 0},         // too many days
		{Date: "2099-01-01", Start: "18:00", End: "22:00", Days: 1, Seats: 1, BonusPaise: 10}, // too far
	} {
		if _, err := f.svc.CreateShifts(ctx, in, by); err == nil {
			t.Fatalf("accepted %+v", in)
		}
	}
	open(ShiftInput{ZoneID: &park, Date: date, Start: "18:00", End: "22:00", Days: 2, Seats: 1, BonusPaise: 15000})
	open(ShiftInput{Date: date, Start: "21:00", End: "01:00", Days: 1, Seats: 5}) // every zone, past midnight, overlaps
	open(ShiftInput{ZoneID: &lake, Date: date, Start: "18:00", End: "22:00", Days: 1, Seats: 5})

	a, b := f.inZone(t, park), f.inZone(t, park)
	got, err := f.svc.ShiftsFor(ctx, a)
	if err != nil || len(got.Shifts) != 3 {
		t.Fatalf("park rider sees %+v %v", got, err)
	}
	evening, late, nextDay := got.Shifts[0], got.Shifts[1], got.Shifts[2]
	if late.EndsAt.Sub(late.StartsAt) != 4*time.Hour || nextDay.StartsAt.Sub(evening.StartsAt) != 24*time.Hour {
		t.Fatalf("hours: %+v", got.Shifts)
	}

	// One seat: the first rider gets it, the other is told, and it frees up again.
	if got, err = f.svc.BookShift(ctx, a, evening.ID); err != nil || got.Shifts[0].Status != "booked" || got.Shifts[0].SeatsLeft != 0 {
		t.Fatalf("book: %+v %v", got, err)
	}
	if _, err := f.svc.BookShift(ctx, a, evening.ID); !errors.Is(err, errShiftFull) {
		t.Fatalf("book twice: %v", err)
	}
	if _, err := f.svc.BookShift(ctx, b, evening.ID); !errors.Is(err, errShiftFull) {
		t.Fatalf("full: %v", err)
	}
	if _, err := f.svc.BookShift(ctx, a, late.ID); !errors.Is(err, errShiftClash) {
		t.Fatalf("clash: %v", err)
	}
	if got, err = f.svc.CancelBooking(ctx, a, evening.ID); err != nil || got.Shifts[0].Status != "open" {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	if _, err := f.svc.BookShift(ctx, a, evening.ID); err != nil {
		t.Fatalf("book again: %v", err)
	}
	if _, err := f.svc.BookShift(ctx, b, late.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.BookShift(ctx, f.inZone(t, lake), nextDay.ID); !errors.Is(err, errOtherZone) {
		t.Fatalf("other zone: %v", err)
	}
	if _, err := f.svc.BookShift(ctx, uuid.New(), late.ID); !errors.Is(err, errKYCNeeded) {
		t.Fatalf("no documents: %v", err)
	}

	// 17:40: too late to cancel, and one reminder goes out.
	*f.clock = f.clock.Add(7*time.Hour + 40*time.Minute)
	if _, err := f.svc.CancelBooking(ctx, a, evening.ID); !errors.Is(err, errShiftLate) {
		t.Fatalf("late cancel: %v", err)
	}
	for range 2 {
		if err := f.svc.ShiftWork(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if m := f.news(t, TopicShift); len(m) != 1 || m[0]["reason"] != "soon" || m[0]["rider_id"] != a.String() {
		t.Fatalf("reminders: %v", m)
	}

	// Rider a is online for the whole shift but an hour; b never turns up.
	online := func(until time.Time) {
		for ; f.clock.Before(until); *f.clock = f.clock.Add(time.Minute) {
			if _, err := f.svc.GoOnline(ctx, a, pLat, pLng); err != nil {
				t.Fatal(err)
			}
		}
	}
	online(evening.StartsAt.Add(2 * time.Hour))
	if h, _ := f.svc.Home(ctx, a); h.NextShift == nil || h.NextShift.OnlineMinutes < 118 {
		t.Fatalf("home during the shift: %+v", h.NextShift)
	}
	*f.clock = f.clock.Add(30 * time.Minute)
	online(evening.EndsAt)
	*f.clock = late.EndsAt.Add(5 * time.Minute)
	for range 2 {
		if err := f.svc.ShiftWork(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = f.svc.ShiftsFor(ctx, a)
	if len(got.Past) != 1 || got.Past[0].Status != "attended" || got.Past[0].BonusPaise != 15000 || got.Past[0].OnlineMinutes < 205 || got.Past[0].OnlineMinutes > 212 {
		t.Fatalf("attended: %+v", got.Past)
	}
	if got, _ = f.svc.ShiftsFor(ctx, b); len(got.Past) != 1 || got.Past[0].Status != "missed" || got.Past[0].BonusPaise != 0 {
		t.Fatalf("missed: %+v", got.Past)
	}
	if m := f.news(t, TopicRiderMoney); len(m) != 1 || m[0]["amount_paise"] != 15000.0 || m[0]["kind"] != MoneyIncentive {
		t.Fatalf("bonus booked: %v", m)
	}
	weeks, err := f.svc.Weeks(ctx, a, 1)
	if h, _ := f.svc.Home(ctx, a); err != nil || h.TodayBonusPaise != 15000 || weeks[0].BonusPaise != 15000 {
		t.Fatalf("bonus shown: %+v %+v %v", h, weeks, err)
	}

	// Ops calls the second day off: the rider hears about it.
	if _, err := f.svc.BookShift(ctx, a, nextDay.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CancelShift(ctx, nextDay.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CancelShift(ctx, evening.ID); !errors.Is(err, errShiftOver) {
		t.Fatalf("cancel a past shift: %v", err)
	}
	if m := f.news(t, TopicShift); len(m) != 2 || m[1]["reason"] != "cancelled" {
		t.Fatalf("cancelled news: %v", m)
	}
	all, err := f.svc.AdminShifts(ctx, date)
	if err != nil || len(all) != 4 || all[0].Attended+all[1].Attended != 1 {
		t.Fatalf("admin list: %+v %v", all, err)
	}
	riders, err := f.svc.ShiftRiders(ctx, evening.ID)
	if err != nil || len(riders) != 1 || riders[0].Name != "Test Rider" || riders[0].Status != "attended" {
		t.Fatalf("admin riders: %+v %v", riders, err)
	}
}

func TestExtraPay(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	rider := f.online(t, 200)
	zone := uuid.New()
	pay := func(change func(*OrderEvent)) Offer {
		t.Helper()
		e := accepted(uuid.New())
		e.ZoneID = &zone
		change(&e)
		f.event(t, e, "accepted", uuid.Nil)
		os, err := f.svc.Offers(ctx, rider)
		if err != nil || len(os) != 1 {
			t.Fatalf("offers: %+v %v", os, err)
		}
		f.event(t, e, "cancelled", uuid.Nil)
		return os[0]
	}
	plain := pay(func(*OrderEvent) {})
	if plain.ExtraPaise != 0 {
		t.Fatalf("no extra pay is on: %+v", plain)
	}
	// 80% of the ₹20 the customer paid.
	o := pay(func(e *OrderEvent) { e.SurgeFeePaise, e.SurgeReason = 2000, "rain" })
	if o.ExtraPaise != 1600 || o.ExtraReason != "rain" || o.PayoutPaise != plain.PayoutPaise+1600 {
		t.Fatalf("surge share: %+v", o)
	}
	if _, err := f.svc.StartBoost(ctx, BoostInput{Reason: "sunny", ExtraPaise: 1000, Hours: 2}, uuid.New()); err == nil {
		t.Fatal("bad reason accepted")
	}
	if _, err := f.svc.StartBoost(ctx, BoostInput{Reason: "festival", ExtraPaise: 500, Hours: 2}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StartBoost(ctx, BoostInput{ZoneID: &zone, Reason: "rain", ExtraPaise: 2500, Hours: 2}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	// The higher one, never both.
	if o := pay(func(e *OrderEvent) { e.SurgeFeePaise, e.SurgeReason = 2000, "demand" }); o.ExtraPaise != 2500 || o.ExtraReason != "rain" {
		t.Fatalf("zone boost: %+v", o)
	}
	if o := pay(func(e *OrderEvent) { e.ZoneID = nil }); o.ExtraPaise != 500 {
		t.Fatalf("boost everywhere: %+v", o)
	}
	if err := f.svc.StopBoost(ctx, &zone); err != nil {
		t.Fatal(err)
	}
	if h, _ := f.svc.Home(ctx, rider); h.Boost == nil || h.Boost.ExtraPaise != 500 {
		t.Fatalf("home: %+v", h.Boost)
	}
	// It ends by itself.
	*f.clock = f.clock.Add(121 * time.Minute)
	if on, err := f.svc.Boosts(ctx); err != nil || len(on) != 0 {
		t.Fatalf("still on: %+v %v", on, err)
	}
}
