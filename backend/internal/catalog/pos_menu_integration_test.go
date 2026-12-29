package catalog

import (
	"context"
	"encoding/json"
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

// A till's menu and stock (#48) against real Postgres, rolled back.
func TestPosMenu(t *testing.T) {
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
	var rid uuid.UUID
	must(tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, address, area, location, avg_cost_for_two_paise)
		VALUES ('pos-'||gen_random_uuid(), 'Till Test', 'x', 'x', ST_SetSRID(ST_MakePoint(88.35, 22.55), 4326)::geography, 40000) RETURNING id`).Scan(&rid))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)
	m := NewMenuEditor(tx, svc, blob.Disk{Dir: t.TempDir()}, "http://media.test", log)

	mains, err := m.CreateCategory(ctx, rid, CategoryInput{Name: "Mains"})
	must(err)
	rice, err := m.SaveItem(ctx, rid, nil, ItemInput{
		CategoryID: mains, Name: "Fried Rice", Description: "Smoky", IsVeg: true, SpiceLevel: 2,
		Variants: []VariantInput{{Name: "Half", PricePaise: 9000}, {Name: "Full", PricePaise: 15000}},
	})
	must(err)
	ours, err := m.SaveItem(ctx, rid, nil, ItemInput{CategoryID: mains, Name: "House special", PricePaise: 20000})
	must(err)

	sync := func(body string) (PosSyncResult, error) {
		t.Helper()
		var in PosMenuInput
		must(json.Unmarshal([]byte(body), &in))
		return m.PosSync(ctx, rid, in)
	}
	find := func(name string) PosItem {
		t.Helper()
		menu, err := m.PosMenu(ctx, rid)
		must(err)
		for _, c := range menu.Categories {
			for _, i := range c.Items {
				if i.Name == name {
					return i
				}
			}
		}
		t.Fatalf("%s isn't on the menu: %+v", name, menu)
		return PosItem{}
	}
	half := find("Fried Rice").Variants[0].ID

	// First time: linked by name, sizes keep their ids, one dish is new.
	const first = `{"categories":[
		{"name":"mains ","items":[{"code":"R1","name":"Fried rice","is_veg":true,"price_paise":9500,"variants":[{"name":"half","price_paise":9500},{"name":"Full","price_paise":16000}]}]},
		{"name":"Sweets","items":[{"code":"S1","name":"Mishti Doi","is_veg":true,"price_paise":6000,"is_available":false},{"code":"S2","name":"Payesh","is_veg":true,"price_paise":7000}]}]}`
	res, err := sync(first)
	must(err)
	if res != (PosSyncResult{Created: 2, Updated: 1}) {
		t.Fatalf("first sync %+v", res)
	}
	got := find("Fried rice")
	if got.ItemID != rice || *got.Code != "R1" || got.PricePaise != 9500 || got.Variants[0].ID != half || got.Description != "Smoky" {
		t.Fatalf("rice %+v", got)
	}
	if find("Mishti Doi").IsAvailable || !find("Payesh").IsAvailable {
		t.Fatal("stock from the menu")
	}
	page, err := svc.RestaurantPage(ctx, rid)
	must(err)
	if len(page.Menu) != 2 || page.Menu[0].Items[0].SpiceLevel != 2 {
		t.Fatalf("lost what the till doesn't know: %+v", page.Menu)
	}

	// The same again changes nothing.
	if res, err = sync(first); err != nil || res != (PosSyncResult{Unchanged: 3}) {
		t.Fatalf("repeat %+v %v", res, err)
	}
	// A dish gone from the till goes off sale; one made only here stays.
	res, err = sync(`{"categories":[{"name":"Mains","items":[{"code":"S2","name":"Nolen Payesh","is_veg":true,"price_paise":8000},{"code":"S1","name":"Mishti Doi","is_veg":true,"price_paise":6000}]}]}`)
	must(err)
	if res != (PosSyncResult{Updated: 2, Hidden: 1}) || find("Fried rice").IsAvailable || !find("House special").IsAvailable || find("House special").ItemID != ours {
		t.Fatalf("hide %+v", res)
	}

	// Mistakes name the place and change nothing.
	_, err = sync(`{"categories":[{"name":"Mains","items":[{"code":"N1","name":"New","price_paise":100},{"code":"N2","name":"Bad","price_paise":0}]}]}`)
	wantFields(t, err, map[string]string{"categories.0.items.1.price_paise": "range"})
	menu, _ := m.PosMenu(ctx, rid)
	for _, i := range menu.Categories[0].Items {
		if i.Name == "New" {
			t.Fatal("half a sync was saved")
		}
	}
	_, err = sync(`{"categories":[{"name":"A","items":[{"code":"X","name":"One","price_paise":100},{"code":"X","name":"Two","price_paise":100}]}]}`)
	wantFields(t, err, map[string]string{"categories.0.items.1.code": "duplicate"})
	_, err = sync(`{"categories":[]}`)
	wantFields(t, err, map[string]string{"categories": "required"})

	unknown, err := m.PosStock(ctx, rid, map[string]bool{"S2": false, "R1": true, "ZZ": true})
	must(err)
	if len(unknown) != 1 || unknown[0] != "ZZ" || find("Nolen Payesh").IsAvailable || !find("Fried rice").IsAvailable {
		t.Fatalf("stock %v", unknown)
	}
}
