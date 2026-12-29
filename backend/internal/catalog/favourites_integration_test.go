package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

// Favourites and collections (#34) against real Postgres, rolled back.
func TestFavourites(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM catalog.zones`)
	must(err)
	const lat, lng = 23.30, 87.30
	add := func(name string, dLat float64) (rest, dish uuid.UUID) {
		must(tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, address, area, location, avg_cost_for_two_paise)
			VALUES ('fav-'||gen_random_uuid(), $1, 'x', 'Test Area', ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography, 40000) RETURNING id`,
			name, lng, lat+dLat).Scan(&rest))
		must(tx.QueryRow(ctx, `WITH c AS (INSERT INTO catalog.menu_categories (restaurant_id, name) VALUES ($1, 'All') RETURNING id)
			INSERT INTO catalog.menu_items (restaurant_id, category_id, name, price_paise, is_veg) SELECT $1, id, 'Roll', 9000, false FROM c RETURNING id`, rest).Scan(&dish))
		return rest, dish
	}
	near, nearDish := add("Near", 0.005)
	far, _ := add("Far", 0.5) // about 55 km away
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := NewFavourites(tx, svc)
	me, other := uuid.New(), uuid.New()

	for range 2 { // saving twice is one favourite
		must(f.SetFavourite(ctx, me, near, false, true))
		must(f.SetFavourite(ctx, me, far, false, true))
		must(f.SetFavourite(ctx, me, nearDish, true, true))
	}
	if err := f.SetFavourite(ctx, me, uuid.New(), false, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown restaurant: %v", err)
	}
	page, err := f.Page(ctx, me, lat, lng)
	must(err)
	if len(page.Favourites) != 3 {
		t.Fatalf("got %d favourites, want 3", len(page.Favourites))
	}
	ids := map[uuid.UUID]uuid.UUID{}
	for _, x := range page.Favourites {
		if x.DeliversHere != (x.Restaurant.ID == near) {
			t.Errorf("%s: delivers_here = %v", x.Restaurant.Name, x.DeliversHere)
		}
		if x.Restaurant.EtaMinutes == 0 {
			t.Errorf("%s has no ETA", x.Restaurant.Name)
		}
		if x.Dish != nil {
			if x.Dish.ID != nearDish || x.Dish.PricePaise != 9000 {
				t.Errorf("dish = %+v", x.Dish)
			}
			ids[nearDish] = x.ID
		} else {
			ids[x.Restaurant.ID] = x.ID
		}
	}

	l, err := f.CreateFavouriteList(ctx, me, "  Friday   night ")
	must(err)
	if l.Name != "Friday night" {
		t.Errorf("name = %q", l.Name)
	}
	if _, err := f.CreateFavouriteList(ctx, me, strings.Repeat("x", 41)); !errors.Is(err, ErrInvalid) {
		t.Errorf("long name: %v", err)
	}
	must(f.SetInFavouriteList(ctx, me, l.ID, ids[near], true))
	must(f.SetInFavouriteList(ctx, me, l.ID, ids[near], true))
	must(f.SetInFavouriteList(ctx, me, l.ID, ids[nearDish], true))
	// Someone else can't see, change or fill it.
	if err := f.SetInFavouriteList(ctx, other, l.ID, ids[near], true); !errors.Is(err, ErrNotFound) {
		t.Errorf("other person adding: %v", err)
	}
	if err := f.RenameFavouriteList(ctx, other, l.ID, "Mine now"); !errors.Is(err, ErrNotFound) {
		t.Errorf("other person renaming: %v", err)
	}
	must(f.SetInFavouriteList(ctx, other, l.ID, ids[near], false))
	if p, err := f.Page(ctx, other, lat, lng); err != nil || len(p.Favourites)+len(p.Lists) != 0 {
		t.Errorf("other person sees %+v, %v", p, err)
	}

	// Un-saving also takes it out of the collection.
	must(f.SetFavourite(ctx, me, near, false, false))
	page, err = f.Page(ctx, me, lat, lng)
	must(err)
	if len(page.Favourites) != 2 || len(page.Lists) != 1 || len(page.Lists[0].FavouriteIDs) != 1 || page.Lists[0].FavouriteIDs[0] != ids[nearDish] {
		t.Fatalf("after removing: %+v", page)
	}
	data, err := f.MyData(ctx, me)
	must(err)
	if !strings.Contains(string(data), "Friday night") || !strings.Contains(string(data), "Roll") {
		t.Errorf("my data = %s", data)
	}
	must(EraseCustomer(ctx, tx, me))
	page, err = f.Page(ctx, me, lat, lng)
	must(err)
	if len(page.Favourites)+len(page.Lists) != 0 {
		t.Errorf("after erasing: %+v", page)
	}
	// Last: a failed statement ends the transaction.
	_, err = f.CreateFavouriteList(ctx, me, "Lunch")
	must(err)
	if _, err := f.CreateFavouriteList(ctx, me, "LUNCH"); !errors.Is(err, ErrConflict) {
		t.Errorf("same name: %v", err)
	}
}
