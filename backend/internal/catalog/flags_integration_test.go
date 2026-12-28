package catalog

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/flags"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// Feature flags (#31) against the database, in a rolled-back transaction.
func TestFlags(t *testing.T) {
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
	if _, err := tx.Exec(ctx, `DELETE FROM catalog.zones; DELETE FROM catalog.flags`); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)
	f := NewFlags(tx, svc, log)
	zid, err := svc.CreateZone(ctx, ZoneInput{Name: "Park Street", Polygon: [][2]float64{{88.34, 22.54}, {88.37, 22.54}, {88.37, 22.57}, {88.34, 22.57}}})
	if err != nil {
		t.Fatal(err)
	}
	admin := uuid.New()
	for _, bad := range []flags.Flag{{Key: "Bad Key"}, {Key: "ok_key", Percent: 120}, {Key: "ok_key", Groups: []string{"aliens"}}, {Key: "ok_key", Zones: []uuid.UUID{uuid.New()}}} {
		if err := f.Save(ctx, bad, admin); err == nil {
			t.Fatalf("saved a bad flag %+v", bad)
		}
	}
	must := func(fl flags.Flag) {
		t.Helper()
		if err := f.Save(ctx, fl, admin); err != nil {
			t.Fatal(err)
		}
	}
	must(flags.Flag{Key: "tips", Enabled: true, Percent: 100})
	must(flags.Flag{Key: "new_checkout", Enabled: true, Percent: 100, Zones: []uuid.UUID{zid}, Groups: []string{flags.GroupCustomer}})
	must(flags.Flag{Key: "rider_beta", Enabled: false, Percent: 100})

	customer := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleCustomer}}}
	customer.Subject = uuid.NewString()
	inside, outside := &geo.Point{Lat: 22.55, Lng: 88.355}, &geo.Point{Lat: 22.65, Lng: 88.45}
	got, err := f.For(ctx, customer, inside)
	if err != nil || !got["tips"] || !got["new_checkout"] || got["rider_beta"] || len(got) != 3 {
		t.Fatalf("customer inside: %v %v", got, err)
	}
	if got, _ := f.For(ctx, customer, outside); got["new_checkout"] {
		t.Fatal("zone flag on outside the zone")
	}
	if got, _ := f.For(ctx, nil, inside); got["new_checkout"] || !got["tips"] {
		t.Fatalf("guest: %v", got)
	}
	// Cached for 30 s; a save on this instance clears it at once.
	must(flags.Flag{Key: "tips", Enabled: false, Percent: 100})
	if got, _ := f.For(ctx, customer, nil); got["tips"] {
		t.Fatal("switching a flag off didn't show")
	}
	if err := f.Delete(ctx, "rider_beta"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete(ctx, "rider_beta"); err == nil {
		t.Fatal("deleted a missing flag")
	}
	all, _ := f.All(ctx)
	if len(all) != 2 || all[0].Key != "new_checkout" {
		t.Fatalf("admin list %+v", all)
	}
}
