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
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

// Search, filters, home feed and banners against real Postgres (rolled back).
func TestDiscovery(t *testing.T) {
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
	// A quiet spot far from the seed data, no zones, no banners.
	for _, q := range []string{`DELETE FROM catalog.zones`, `DELETE FROM catalog.banners`} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const lat, lng = 23.30, 87.30
	add := func(name string, cuisines []string, dLat float64, rating float64, count int, costRupees int, veg bool, dishes ...string) uuid.UUID {
		var id, cat uuid.UUID
		err := tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, cuisines, address, area, location, avg_cost_for_two_paise,
			is_pure_veg, rating, rating_count, prep_time_minutes)
			VALUES ('disc-'||gen_random_uuid(), $1, $2, 'x', 'Test Area', ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography, $5, $6, $7, $8, 15)
			RETURNING id`, name, cuisines, lng, lat+dLat, costRupees*100, veg, rating, count).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `INSERT INTO catalog.menu_categories (restaurant_id, name) VALUES ($1, 'All') RETURNING id`, id).Scan(&cat); err != nil {
			t.Fatal(err)
		}
		for _, d := range dishes {
			if _, err := tx.Exec(ctx, `INSERT INTO catalog.menu_items (restaurant_id, category_id, name, description, price_paise, is_veg)
				VALUES ($1, $2, $3, 'house special', 20000, $4)`, id, cat, d, veg); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	biryaniHouse := add("Biryani House", []string{"biryani", "mughlai"}, 0.005, 4.5, 3000, 600, false, "Kolkata Mutton Biryani", "Chicken Chaap")
	add("Green Thali", []string{"thali", "bengali"}, 0.01, 4.3, 900, 300, true, "Veg Thali", "Veg Biryani")
	add("Far Chinese", []string{"chinese"}, 0.06, 3.9, 400, 500, false, "Chilli Chicken")

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)

	// Filters and sorting on the list.
	res, err := svc.Nearby(ctx, NearbyParams{Lat: lat, Lng: lng, RadiusM: 10000, Limit: 20, Filters: Filters{PureVeg: true}})
	if err != nil || res.Total != 1 || res.Restaurants[0].Name != "Green Thali" {
		t.Fatalf("veg filter: %v %+v", err, res)
	}
	res, _ = svc.Nearby(ctx, NearbyParams{Lat: lat, Lng: lng, RadiusM: 10000, Limit: 20, Filters: Filters{Sort: SortCostLow}})
	if names(res.Restaurants)[0] != "Green Thali" || res.Total != 3 {
		t.Fatalf("cost sort: %v", names(res.Restaurants))
	}
	res, _ = svc.Nearby(ctx, NearbyParams{Lat: lat, Lng: lng, RadiusM: 10000, Limit: 2})
	if len(res.Restaurants) != 2 || res.Total != 3 {
		t.Fatalf("limit: %d of %d", len(res.Restaurants), res.Total)
	}

	// Dish search: exact word, typo, partial word; nothing for nonsense.
	for _, q := range []string{"biryani", "biriyani", "biry", "Mutton"} {
		sr, err := svc.Search(ctx, lat, lng, q, DietFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(sr.Dishes) == 0 || sr.Dishes[0].Dishes[0].Name == "" {
			t.Fatalf("search %q found no dishes: %+v", q, sr)
		}
		if q == "biryani" && (len(sr.Dishes) != 2 || len(sr.Restaurants) != 1 || sr.Restaurants[0].ID != biryaniHouse) {
			t.Fatalf("search biryani: %d dish groups, %d restaurants", len(sr.Dishes), len(sr.Restaurants))
		}
	}
	if sr, _ := svc.Search(ctx, lat, lng, "xqzv", DietFilter{}); len(sr.Dishes) != 0 {
		t.Fatalf("nonsense matched %+v", sr.Dishes)
	}

	// Diet filters (#39): in search, in the list, and with nothing typed.
	if _, err := tx.Exec(ctx, `UPDATE catalog.menu_items SET diet_tags = '{vegan,low_oil}', calories = 420 WHERE name = 'Veg Biryani'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE catalog.menu_items SET diet_tags = '{high_protein}', calories = 700, protein_g = 30 WHERE name = 'Kolkata Mutton Biryani'`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ q, diet, want string }{
		{"biryani", "vegan", "Veg Biryani"}, {"biryani", "high_protein", "Kolkata Mutton Biryani"},
		{"", "vegan,low_oil", "Veg Biryani"}, {"", "light", "Veg Biryani"}, {"biryani", "veg", "Veg Biryani"}, {"", "jain", ""}, {"", "vegan,high_protein", ""},
	} {
		d, _ := ParseDiet(c.diet)
		sr, err := svc.Search(ctx, lat, lng, c.q, d)
		if err != nil {
			t.Fatal(err)
		}
		if c.want == "" {
			if len(sr.Dishes) != 0 {
				t.Fatalf("diet %s: %+v", c.diet, sr.Dishes)
			}
			continue
		}
		if len(sr.Dishes) != 1 || len(sr.Dishes[0].Dishes) != 1 || sr.Dishes[0].Dishes[0].Name != c.want {
			t.Fatalf("search %q diet %s: %+v", c.q, c.diet, sr.Dishes)
		}
		if c.diet == "vegan" && len(sr.Restaurants) != 0 {
			t.Fatalf("a restaurant without vegan dishes was listed: %v", names(sr.Restaurants))
		}
	}
	d, _ := ParseDiet("vegan")
	res, err = svc.Nearby(ctx, NearbyParams{Lat: lat, Lng: lng, RadiusM: 10000, Limit: 20, Filters: Filters{Diet: d}})
	if err != nil || res.Total != 1 || res.Restaurants[0].Name != "Green Thali" {
		t.Fatalf("vegan list: %v %v", err, names(res.Restaurants))
	}

	// Banners: validation, live window, restaurant must deliver here.
	media := blob.Disk{Dir: t.TempDir()}
	ba := NewBannerAdmin(tx, svc, media, "http://media.test", log)
	_, err = ba.Create(ctx, BannerInput{Title: "x", TargetKind: "collection", Target: "nope"})
	wantFields(t, err, map[string]string{"title": "length", "target": "format"})
	_, err = ba.Create(ctx, BannerInput{Title: "Gone", TargetKind: "restaurant", Target: uuid.NewString(), IsActive: true})
	wantFields(t, err, map[string]string{"target": "not_found"})
	if _, err := ba.Create(ctx, BannerInput{Title: "Biryani week", TargetKind: "restaurant", Target: biryaniHouse.String(), IsActive: true}); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(24 * time.Hour)
	if _, err := ba.Create(ctx, BannerInput{Title: "Starts tomorrow", TargetKind: "search", Target: "Rolls", StartsAt: &later, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	off, err := ba.Create(ctx, BannerInput{Title: "Switched off", TargetKind: "cuisine", Target: "thali"})
	if err != nil {
		t.Fatal(err)
	}

	feed, err := svc.Home(ctx, lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Banners) != 1 || feed.Banners[0].Title != "Biryani week" {
		t.Fatalf("live banners: %+v", feed.Banners)
	}
	if len(feed.Cuisines) == 0 || len(feed.Collections) == 0 {
		t.Fatalf("feed: %+v", feed)
	}
	for _, c := range feed.Collections {
		if c.Key == CollectionPureVeg {
			t.Fatal("a collection with one restaurant should be hidden")
		}
	}
	// An edit shows at once (cache dropped).
	if err := ba.Update(ctx, off, BannerInput{Title: "Thali time", TargetKind: "cuisine", Target: "Thali", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	feed, _ = svc.Home(ctx, lat, lng)
	if len(feed.Banners) != 2 || feed.Banners[1].Target != "thali" {
		t.Fatalf("after edit: %+v", feed.Banners)
	}
	// Picture, then delete removes it.
	imgURL, err := ba.SetImage(ctx, off, testPNG(t, 2400, 800))
	if err != nil {
		t.Fatal(err)
	}
	list, _ := ba.List(ctx)
	if len(list) != 3 || list[2].ImageURL != imgURL || !list[2].LiveNow {
		t.Fatalf("admin list: %+v", list)
	}
	if err := ba.Delete(ctx, off); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Get(ctx, imgURL[len("http://media.test/"):]); err == nil {
		t.Fatal("banner image kept after delete")
	}
	// Outside every restaurant's reach: empty feed, no error.
	if feed, err := svc.Home(ctx, 10, 10); err != nil || len(feed.Collections) != 0 {
		t.Fatalf("empty area: %v %+v", err, feed)
	}
}
