package main

import (
	"context"
	"github.com/google/uuid"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

// Runs against a migrated database (make up migrate). Skipped when
// DATABASE_URL is unset. All writes are rolled back.
func TestSeedAndNearbyQueries(t *testing.T) {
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
	q := catalogdb.New(tx)

	if _, err := Seed(ctx, q); err != nil {
		t.Fatal(err)
	}
	// Seeding twice must not duplicate anything.
	if _, err := Seed(ctx, q); err != nil {
		t.Fatal(err)
	}
	oq := ordersdb.New(tx)
	if _, err := tx.Exec(ctx, `DELETE FROM orders.coupon_redemptions; DELETE FROM orders.coupons`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := SeedCoupons(ctx, oq, uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	if cs, err := oq.ListCoupons(ctx); err != nil || len(cs) != 3 {
		t.Fatalf("coupons: %d %v", len(cs), err)
	}

	// Park Street: nearest first, within 3 km.
	rows, err := q.ListNearbyRestaurants(ctx, catalogdb.ListNearbyRestaurantsParams{
		Lat: 22.5535, Lng: 88.3520, RadiusM: 3000, MaxResults: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 || rows[0].Slug != "park-street-thakurbari" {
		t.Fatalf("expected Thakurbari first near Park Street, got %+v", rows)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].DistanceM < rows[i-1].DistanceM {
			t.Fatalf("not sorted by distance at %d", i)
		}
		if rows[i].DistanceM > 3000 {
			t.Fatalf("%s is outside the radius", rows[i].Slug)
		}
	}

	// Cuisine and fuzzy name search across the city.
	byCuisine, err := q.ListNearbyRestaurants(ctx, catalogdb.ListNearbyRestaurantsParams{
		Lat: 22.5535, Lng: 88.3520, RadiusM: 15000, MaxResults: 50,
		Query: pgtypeText("Biryani"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(byCuisine) < 2 {
		t.Fatalf("expected at least 2 biryani places, got %d", len(byCuisine))
	}

	r := rows[0]
	cats, err := q.ListMenuCategories(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := q.ListMenuItems(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != len(bengaliMenu) {
		t.Fatalf("want %d categories after reseed, got %d", len(bengaliMenu), len(cats))
	}
	want := 0
	for _, c := range bengaliMenu {
		want += len(c.Items)
	}
	if len(items) != want {
		t.Fatalf("want %d items after reseed, got %d", want, len(items))
	}

	// Sizes and add-ons survive a reseed exactly once.
	vs, err := q.ListVariantsForRestaurant(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 {
		t.Fatalf("want Kosha Mangsho's 2 sizes after reseed, got %d", len(vs))
	}

	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM catalog.restaurants`).Scan(&n); err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	if n < len(restaurants) {
		t.Fatalf("want at least %d restaurants, got %d", len(restaurants), n)
	}
}

func pgtypeText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
