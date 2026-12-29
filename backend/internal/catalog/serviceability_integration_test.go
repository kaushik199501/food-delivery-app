package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// Zones and hours against real PostGIS. Everything runs in a rolled-back
// transaction. Skipped without DATABASE_URL.
func TestZonesAndHours(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM catalog.zones`); err != nil {
		t.Fatal(err)
	}
	q := catalogdb.New(tx)
	svc := NewService(q, cache.NewMemory(), time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mk := func(slug string, lat, lng float64) uuid.UUID {
		id, err := q.UpsertRestaurant(ctx, catalogdb.UpsertRestaurantParams{
			Slug: slug, Name: slug, Cuisines: []string{"bengali"}, Address: "x", Area: "x", Lat: lat, Lng: lng,
			AvgCostForTwoPaise: 50000, PrepTimeMinutes: 20,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	parkStreet := mk("zt-park-street", 22.5535, 88.3520)
	saltLake := mk("zt-salt-lake", 22.5800, 88.4200)
	customer := geo.Point{Lat: 22.5500, Lng: 88.3550}

	// No zones: everything nearby is listed and deliverable.
	res, err := svc.Nearby(ctx, NearbyParams{Lat: customer.Lat, Lng: customer.Lng, RadiusM: 15000, Limit: 100})
	if err != nil || res.Zone.Status != ZoneOK || !contains(res, parkStreet) || !contains(res, saltLake) {
		t.Fatalf("no zones: %+v %v", res.Zone, err)
	}

	// A zone around central Kolkata (Park Street inside, Salt Lake outside).
	central := ZoneInput{Name: "Central", Polygon: [][2]float64{{88.33, 22.53}, {88.38, 22.53}, {88.38, 22.57}, {88.33, 22.57}}}
	zid, err := svc.CreateZone(ctx, central)
	if err != nil {
		t.Fatal(err)
	}
	res, _ = svc.Nearby(ctx, NearbyParams{Lat: customer.Lat, Lng: customer.Lng, RadiusM: 15000, Limit: 100})
	if res.Zone.Status != ZoneOK || res.Zone.Name != "Central" || !contains(res, parkStreet) || contains(res, saltLake) {
		t.Fatalf("in zone: %+v", res)
	}
	// Outside every zone: nothing listed.
	if res, _ := svc.Nearby(ctx, NearbyParams{Lat: 22.70, Lng: 88.50, RadiusM: 15000, Limit: 100}); res.Zone.Status != ZoneOutside || len(res.Restaurants) != 0 {
		t.Fatalf("outside: %+v", res)
	}
	// Price check sees the zone and the other zone's restaurant.
	pc, _ := svc.PriceLines(ctx, saltLake, []Choice{{ItemID: uuid.New()}}, &customer, PriceWhen{})
	if pc.Serviceability == nil || pc.Serviceability.SameZone {
		t.Fatalf("salt lake should be out of the customer's zone: %+v", pc.Serviceability)
	}
	// Rain in the zone and a busy kitchen make the ETA longer (#23).
	etaOf := func(res NearbyResult, id uuid.UUID) int {
		for _, r := range res.Restaurants {
			if r.ID == id {
				return r.EtaMinutes
			}
		}
		return -1
	}
	before := etaOf(res, parkStreet)
	if err := svc.SetZoneDelay(ctx, zid, 10, "snow"); err == nil {
		t.Fatal("unknown delay reason accepted")
	}
	if err := svc.SetZoneDelay(ctx, zid, 10, "rain"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetBusy(ctx, parkStreet, 5, 5); err == nil {
		t.Fatal("5 minutes of busy mode accepted")
	}
	busy, err := svc.SetBusy(ctx, parkStreet, 15, 60)
	if err != nil || busy.Until == nil {
		t.Fatalf("busy: %+v %v", busy, err)
	}
	res, _ = svc.Nearby(ctx, NearbyParams{Lat: customer.Lat, Lng: customer.Lng, RadiusM: 15000, Limit: 100})
	if got := etaOf(res, parkStreet); got != before+25 || res.Zone.DelayReason != "rain" {
		t.Fatalf("delayed eta %d (was %d), zone %+v", got, before, res.Zone)
	}
	pc, _ = svc.PriceLines(ctx, parkStreet, []Choice{{ItemID: uuid.New()}}, &customer, PriceWhen{})
	if pc.Restaurant.BusyMinutes != 15 || pc.Serviceability.Zone.DelayMinutes != 10 {
		t.Fatalf("price check: busy %d, zone %+v", pc.Restaurant.BusyMinutes, pc.Serviceability.Zone)
	}
	if _, err := svc.SetBusy(ctx, parkStreet, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetZoneDelay(ctx, zid, 0, ""); err != nil {
		t.Fatal(err)
	}
	res, _ = svc.Nearby(ctx, NearbyParams{Lat: customer.Lat, Lng: customer.Lng, RadiusM: 15000, Limit: 100})
	if got := etaOf(res, parkStreet); got != before {
		t.Fatalf("back to normal: %d, want %d", got, before)
	}

	// The incident switch (#30): minutes and a fee together, then off again.
	if err := svc.SetIncident(ctx, zid, Incident{ExtraFeePaise: 2000}); err == nil {
		t.Fatal("a fee without a reason accepted")
	}
	if err := svc.SetIncident(ctx, zid, Incident{Paused: true}); err == nil {
		t.Fatal("a pause without a reason accepted")
	}
	if err := svc.SetIncident(ctx, zid, Incident{ExtraFeePaise: 20000, DelayReason: "rain"}); err == nil {
		t.Fatal("₹200 fee accepted")
	}
	if err := svc.SetIncident(ctx, zid, Incident{DelayMinutes: 15, DelayReason: "rain", ExtraFeePaise: 2000}); err != nil {
		t.Fatal(err)
	}
	pc, _ = svc.PriceLines(ctx, parkStreet, []Choice{{ItemID: uuid.New()}}, &customer, PriceWhen{})
	if pc.Serviceability.Zone.DelayMinutes != 15 || pc.Serviceability.Zone.ExtraFeePaise != 2000 || pc.Serviceability.Zone.Status != ZoneOK {
		t.Fatalf("incident: %+v", pc.Serviceability.Zone)
	}
	// A fee alone (no extra minutes) keeps its reason.
	if err := svc.SetIncident(ctx, zid, Incident{DelayReason: "demand", ExtraFeePaise: 1000}); err != nil {
		t.Fatal(err)
	}
	if zs, _ := svc.Zones(ctx); zs[0].ExtraFeePaise != 1000 || zs[0].DelayReason != "demand" {
		t.Fatalf("fee-only incident: %+v", zs[0])
	}
	// "On time" from the older delay switch ends the fee too.
	if err := svc.SetZoneDelay(ctx, zid, 0, ""); err != nil {
		t.Fatal(err)
	}
	if zs, _ := svc.Zones(ctx); zs[0].ExtraFeePaise != 0 || zs[0].DelayReason != "" {
		t.Fatalf("delay off kept the fee: %+v", zs[0])
	}
	if err := svc.SetIncident(ctx, zid, Incident{}); err != nil {
		t.Fatal(err)
	}
	if zs, _ := svc.Zones(ctx); zs[0].ExtraFeePaise != 0 || zs[0].DelayMinutes != 0 || zs[0].DelayReason != "" {
		t.Fatalf("incident not cleared: %+v", zs[0])
	}

	// Pause with a reason.
	if err := svc.PauseZone(ctx, zid, true, ""); err == nil {
		t.Fatal("pausing without a reason should fail")
	}
	if err := svc.PauseZone(ctx, zid, true, "Heavy rain"); err != nil {
		t.Fatal(err)
	}
	if z, _ := svc.ZoneAt(ctx, customer.Lat, customer.Lng); z.Status != ZonePaused || z.Reason != "Heavy rain" {
		t.Fatalf("paused: %+v", z)
	}
	// Bad shapes are refused clearly.
	bow := ZoneInput{Name: "Bow tie", Polygon: [][2]float64{{88.30, 22.50}, {88.32, 22.52}, {88.32, 22.50}, {88.30, 22.52}}}
	if _, err := svc.CreateZone(ctx, bow); err == nil {
		t.Fatal("crossing edges accepted")
	}
	zones, _ := svc.Zones(ctx)
	if len(zones) != 1 || len(zones[0].Polygon) != 5 {
		t.Fatalf("zones: %+v", zones)
	}

	// Hours: replace twice (same keys) and read back; page shows open state.
	week := []Slot{}
	for d := 0; d < 7; d++ {
		week = append(week, Slot{d, "11:00", "15:00"}, Slot{d, "19:00", "23:30"})
	}
	for i := 0; i < 2; i++ {
		if err := svc.SetHours(ctx, parkStreet, week); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := svc.Hours(ctx, parkStreet)
	if len(got) != 14 || got[1].Closes != "23:30" {
		t.Fatalf("hours: %+v", got)
	}
	svc.now = func() time.Time { return time.Date(2027, 1, 4, 10, 0, 0, 0, Kolkata) } // Monday 10:00
	page, err := svc.RestaurantPage(ctx, parkStreet)
	if err != nil || page.Open.OpenNow || page.Open.OpensAt == nil || page.Open.OpensAt.Hour() != 11 {
		t.Fatalf("page open state: %+v %v", page.Open, err)
	}
	if err := svc.SetHours(ctx, parkStreet, []Slot{{1, "11:00", "15:00"}, {1, "14:00", "16:00"}}); err == nil {
		t.Fatal("overlap accepted")
	}
	// Clearing hours means open all day.
	if err := svc.SetHours(ctx, parkStreet, nil); err != nil {
		t.Fatal(err)
	}
	if page, _ := svc.RestaurantPage(ctx, parkStreet); !page.Open.AlwaysOpen {
		t.Fatalf("cleared hours: %+v", page.Open)
	}
	// Last: a duplicate name fails (and aborts this transaction).
	if _, err := svc.CreateZone(ctx, central); !errorsIs(err, ErrConflict) {
		t.Fatalf("duplicate name: %v", err)
	}
}

func errorsIs(err, target error) bool { return err != nil && errors.Is(err, target) }

func contains(res NearbyResult, id uuid.UUID) bool {
	for _, r := range res.Restaurants {
		if r.ID == id {
			return true
		}
	}
	return false
}
