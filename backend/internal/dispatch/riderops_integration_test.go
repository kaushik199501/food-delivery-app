package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
)

func withKYC(t *testing.T, f *fixture) blob.Disk {
	t.Helper()
	box, err := seal.New("ZGV2LW9ubHkta3ljLWtleS1kby1ub3QtdXNlLTMyYnk=")
	if err != nil {
		t.Fatal(err)
	}
	store := blob.Disk{Dir: t.TempDir()}
	f.svc.SetKYC(box, store)
	return store
}

func goodKYC() KYCInput {
	return KYCInput{FullName: " Ravi   Mondal ", Vehicle: "scooter", VehicleNumber: "wb 02 ab 1234",
		LicenceNumber: "WB06 2019 0012345", PAN: "abcpm1234e", BankAccount: "123456789012", IFSC: "sbin0001234"}
}

func codAccepted(id uuid.UUID, total int64) OrderEvent {
	e := accepted(id)
	e.PaymentMethod, e.TotalPaise, e.TipPaise = "cod", total, 0
	return e
}

func TestRiderKYC(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	rider := uuid.New()

	// No documents yet: can't go online.
	if _, err := f.svc.GoOnline(ctx, rider, pLat, pLng); !errors.Is(err, errKYCNeeded) {
		t.Fatalf("want kyc_needed before documents, got %v", err)
	}
	if _, err := f.svc.SubmitKYC(ctx, rider, goodKYC()); !errors.Is(err, errNoKYCStore) {
		t.Fatalf("want kyc_unavailable without a key, got %v", err)
	}
	withKYC(t, f)

	// Typos come back per field.
	bad := goodKYC()
	bad.PAN, bad.LicenceNumber = "ABC", "12"
	var e *Error
	if _, err := f.svc.SubmitKYC(ctx, rider, bad); !errors.As(err, &e) || e.Fields["pan"] == "" || e.Fields["licence_number"] == "" {
		t.Fatalf("want field errors, got %v", err)
	}
	// A bicycle needs no licence or plate.
	bike := goodKYC()
	bike.Vehicle, bike.LicenceNumber, bike.VehicleNumber = "bicycle", "", ""
	if bad := checkKYC(&bike); len(bad) != 0 {
		t.Fatalf("bicycle should need no licence: %v", bad)
	}

	// The simulated bank check fails accounts ending 0000.
	fail := goodKYC()
	fail.BankAccount = "123456780000"
	p, err := f.svc.SubmitKYC(ctx, rider, fail)
	if err != nil || p.KYCStatus != "failed" || p.Checks["bank"].Status != "failed" || p.Checks["pan"].Status != "verified" {
		t.Fatalf("want failed bank check, got %+v %v", p, err)
	}
	if _, err := f.svc.GoOnline(ctx, rider, pLat, pLng); !errors.Is(err, errKYCNeeded) {
		t.Fatalf("failed KYC must not go online, got %v", err)
	}

	// Fixed: verified, numbers stored sealed and shown masked.
	p, err = f.svc.SubmitKYC(ctx, rider, goodKYC())
	if err != nil || p.KYCStatus != "verified" || p.FullName != "Ravi Mondal" || p.VehicleNumber != "WB02AB1234" {
		t.Fatalf("want verified, got %+v %v", p, err)
	}
	if p.Masked["pan"] != "•••• 234E" || p.Masked["bank_account"] != "•••• 9012" {
		t.Fatalf("masking wrong: %v", p.Masked)
	}
	var sealed []byte
	if err := f.pool.QueryRow(ctx, `SELECT kyc_sealed FROM dispatch.riders WHERE rider_id = $1`, rider).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("123456789012")) || bytes.Contains(sealed, []byte("ABCPM1234E")) {
		t.Fatal("KYC numbers stored in plain text")
	}
	if _, err := f.svc.SubmitKYC(ctx, rider, goodKYC()); !errors.Is(err, errKYCDone) {
		t.Fatalf("verified riders can't resubmit, got %v", err)
	}
	if _, err := f.svc.GoOnline(ctx, rider, pLat, pLng); err != nil {
		t.Fatalf("verified rider should go online: %v", err)
	}
	zone := uuid.New()
	if p, err := f.svc.SetZone(ctx, rider, &zone); err != nil || p.ZoneID == nil || *p.ZoneID != zone {
		t.Fatalf("zone not saved: %+v %v", p, err)
	}
	home, err := f.svc.Home(ctx, rider)
	if err != nil || home.KYCStatus != "verified" || home.ZoneID == nil || home.CashLimitPaise != 200000 {
		t.Fatalf("home should show KYC, zone and cash limit: %+v %v", home, err)
	}
	list, err := f.svc.AdminRiders(ctx, "verified", "ravi")
	if err != nil || len(list) != 1 || !list[0].Online {
		t.Fatalf("admin list should show the online rider: %+v %v", list, err)
	}
}

// deliver runs one COD order through to delivery by rider.
func (f *fixture) deliver(t *testing.T, rider uuid.UUID, total int64) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	order := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, codAccepted(order, total)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Accept(ctx, rider, order); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := f.svc.HandleOrderEvent(ctx, OrderEvent{OrderID: order, Status: "delivered"}); err != nil {
		t.Fatal(err)
	}
	return order
}

func outboxEvents(t *testing.T, f *fixture) []MoneyEvent {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT payload FROM dispatch.outbox WHERE topic = $1 ORDER BY id`, TopicRiderMoney)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []MoneyEvent
	for rows.Next() {
		var b []byte
		var e MoneyEvent
		if err := rows.Scan(&b); err != nil || json.Unmarshal(b, &e) != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestCashLimitDepositsAndIncentives(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	admin := uuid.New()
	full := f.online(t, 300)
	other := f.online(t, 900)

	// A two-trip bonus for every zone, running today.
	today := f.clock.In(ist).Format(time.DateOnly)
	inc, err := f.svc.SaveIncentive(ctx, nil, IncentiveInput{Title: "Lunch rush", TripsTarget: 2, BonusPaise: 5000, StartsOn: today, EndsOn: today, Active: true}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveIncentive(ctx, nil, IncentiveInput{Title: "x", TripsTarget: 0, BonusPaise: 5000, StartsOn: today, EndsOn: today}, admin); err == nil {
		t.Fatal("a zero-trip target should be refused")
	}

	// Two cash trips worth ₹1,200 and ₹900: over the ₹2,000 limit.
	f.deliver(t, full, 120000)
	list, err := f.svc.TodayIncentives(ctx, full)
	if err != nil || len(list) != 1 || *list[0].TripsDone != 1 || *list[0].Earned {
		t.Fatalf("one trip in, bonus not earned yet: %+v %v", list, err)
	}
	f.deliver(t, full, 90000)
	list, _ = f.svc.TodayIncentives(ctx, full)
	if *list[0].TripsDone != 2 || !*list[0].Earned {
		t.Fatalf("bonus should be earned after two trips: %+v", list[0])
	}
	// A third trip doesn't pay the same bonus twice.
	cash, err := f.svc.RiderCash(ctx, full)
	if err != nil || cash.CashPaise != 210000 || !cash.OverLimit {
		t.Fatalf("rider should hold ₹2,100 and be over the limit: %+v %v", cash, err)
	}

	// Over the limit: a cash order skips them, a prepaid one doesn't.
	if _, err := f.svc.GoOnline(ctx, full, pLat+300.0/111000, pLng); err != nil {
		t.Fatal(err)
	}
	cod := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, codAccepted(cod, 50000)); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, full); len(got) != 0 {
		t.Fatalf("over-limit rider shouldn't see a cash order, got %v", got)
	}
	if got := offerIDs(t, f.svc, other); len(got) != 1 {
		t.Fatalf("the other rider should see it, got %v", got)
	}
	prepaid := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(prepaid)); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, full); len(got) != 1 || got[0] != prepaid {
		t.Fatalf("over-limit rider should still get prepaid orders, got %v", got)
	}

	// A deposit brings them under; more than they hold is refused.
	if _, err := f.svc.RecordDeposit(ctx, full, 300000, "hub", "", admin); !errors.Is(err, errDepositHigh) {
		t.Fatalf("want deposit_too_high, got %v", err)
	}
	if _, err := f.svc.RecordDeposit(ctx, full, 150000, "hub", "Park St hub #12", admin); err != nil {
		t.Fatal(err)
	}
	cash, _ = f.svc.RiderCash(ctx, full)
	if cash.CashPaise != 60000 || cash.OverLimit || len(cash.Deposits) != 1 {
		t.Fatalf("after deposit: %+v", cash)
	}

	// The ledger hears about the bonus once and the deposit once.
	evs := outboxEvents(t, f)
	if len(evs) != 2 || evs[0].Kind != MoneyIncentive || evs[0].AmountPaise != 5000 || evs[1].Kind != MoneyCashDeposit || evs[1].AmountPaise != 150000 {
		t.Fatalf("outbox events: %+v", evs)
	}

	// Weekly statement: 2 trips, bonus, cash collected and deposited.
	weeks, err := f.svc.Weeks(ctx, full, 8)
	if err != nil || len(weeks) != 8 {
		t.Fatalf("weeks: %v %v", weeks, err)
	}
	w := weeks[0]
	if w.Trips != 2 || w.BonusPaise != 5000 || w.CashPaise != 210000 || w.DepositPaise != 150000 ||
		w.EarnedPaise != w.TripPayPaise+5000 || w.NetPaise != w.EarnedPaise-210000+150000 {
		t.Fatalf("this week's statement is wrong: %+v", w)
	}
	home, _ := f.svc.Home(ctx, full)
	if home.TodayBonusPaise != 5000 || home.TodayTrips != 2 {
		t.Fatalf("home should show today's bonus: %+v", home)
	}
	_ = inc
}

func TestSOS(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	rider := f.online(t, 100)
	a, err := f.svc.RaiseSOS(ctx, rider, nil, nil)
	if err != nil || a.Lat == nil {
		t.Fatalf("SOS should take the last known position: %+v %v", a, err)
	}
	again, _ := f.svc.RaiseSOS(ctx, rider, nil, nil)
	if again.ID != a.ID {
		t.Fatal("pressing again should not open a second alert")
	}
	open, _ := f.svc.ListSOS(ctx, true)
	if len(open) != 1 || open[0].RiderName != "Test Rider" {
		t.Fatalf("admin should see one open alert: %+v", open)
	}
	if _, err := f.svc.ResolveSOS(ctx, a.ID, "", uuid.New()); err == nil {
		t.Fatal("resolving needs a note")
	}
	if _, err := f.svc.ResolveSOS(ctx, a.ID, "Called the rider, minor fall, safe", uuid.New()); err != nil {
		t.Fatal(err)
	}
	if open, _ := f.svc.ListSOS(ctx, true); len(open) != 0 {
		t.Fatalf("resolved alert still open: %+v", open)
	}
}

func pngPhoto(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCustomerUnreachable(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	store := withKYC(t, f)
	rider := f.online(t, 100)
	order := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, codAccepted(order, 45000)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Accept(ctx, rider, order); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StartUnreachable(ctx, rider, order); !errors.Is(err, errNotPicked) {
		t.Fatalf("can't start before pickup, got %v", err)
	}
	if err := f.svc.HandleOrderEvent(ctx, OrderEvent{OrderID: order, Status: "picked_up"}); err != nil {
		t.Fatal(err)
	}
	// Still at the restaurant: too far from the door.
	if _, err := f.svc.StartUnreachable(ctx, rider, order); !errors.Is(err, errTooFar) {
		t.Fatalf("want too_far, got %v", err)
	}
	if _, err := f.svc.GoOnline(ctx, rider, dLat+0.0005, dLng); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StartUnreachable(ctx, uuid.New(), order); !errors.Is(err, errNotYours) {
		t.Fatalf("another rider can't start it, got %v", err)
	}
	u, err := f.svc.StartUnreachable(ctx, rider, order)
	if err != nil || u.CanClose || u.CallsNeeded != 2 || u.Outcome != "discard" {
		t.Fatalf("wait started: %+v %v", u, err)
	}
	// Two quick taps count once.
	u, _ = f.svc.CountCall(ctx, rider, order)
	u, _ = f.svc.CountCall(ctx, rider, order)
	if u.Calls != 1 {
		t.Fatalf("calls within 20 s should count once, got %d", u.Calls)
	}
	*f.clock = f.clock.Add(30 * time.Second)
	u, _ = f.svc.CountCall(ctx, rider, order)
	if u.Calls != 2 || u.CanClose {
		t.Fatalf("two calls but the wait isn't over: %+v", u)
	}
	if _, err := f.svc.CloseUnreachable(ctx, rider, order, pngPhoto(t)); !errors.Is(err, errWaitMore) {
		t.Fatalf("want wait_more, got %v", err)
	}
	// Wait time is measured from the database clock at start: move past it.
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch.unreachable SET started_at = started_at - interval '9 minutes' WHERE order_id = $1`, order); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CloseUnreachable(ctx, rider, order, []byte("not a photo")); !errors.Is(err, errBadPhoto) {
		t.Fatalf("want invalid_photo, got %v", err)
	}
	u, err = f.svc.CloseUnreachable(ctx, rider, order, pngPhoto(t))
	if err != nil || u.ClosedAt == nil {
		t.Fatalf("close: %+v %v", u, err)
	}
	if f.orders.undeliverable[order] != rider {
		t.Fatal("orders wasn't told")
	}
	if _, err := store.Get(ctx, "doorstep/"+order.String()); err != nil {
		t.Fatalf("door photo not stored: %v", err)
	}
	// The cancelled event that follows changes nothing; the trip still pays
	// and the rider is free, with no cash collected.
	if err := f.svc.HandleOrderEvent(ctx, OrderEvent{OrderID: order, Status: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	trips, _ := f.svc.Trips(ctx, rider)
	if len(trips) != 1 || trips[0].Status != "undeliverable" || trips[0].CashPaise != 0 || trips[0].PayoutPaise == 0 {
		t.Fatalf("trip should be paid and undeliverable: %+v", trips)
	}
	home, _ := f.svc.Home(ctx, rider)
	if home.BusyOrderID != nil || home.CashPaise != 0 || home.TodayTrips != 1 {
		t.Fatalf("rider should be free, holding no cash: %+v", home)
	}
	if b, err := f.svc.DoorstepPhoto(ctx, order); err != nil || len(b) == 0 {
		t.Fatalf("admin photo: %v", err)
	}
}
