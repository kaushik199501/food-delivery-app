package catalog

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, x%h, color.RGBA{200, 80, 20, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The menu editor against real Postgres in a rolled-back transaction.
func TestMenuEditor(t *testing.T) {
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
	var rid uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, cuisines, address, area, location, avg_cost_for_two_paise, is_pure_veg)
		VALUES ('menu-test-'||gen_random_uuid(), 'Menu Test', '{Bengali}', '1 Park St', 'Park Street',
		ST_SetSRID(ST_MakePoint(88.35, 22.55), 4326)::geography, 40000, false) RETURNING id`).Scan(&rid)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)
	media := blob.Disk{Dir: t.TempDir()}
	m := NewMenuEditor(tx, svc, media, "http://media.test/", log)

	// Sections: validation, duplicates, create.
	_, err = m.CreateCategory(ctx, rid, CategoryInput{Name: " "})
	wantFields(t, err, map[string]string{"name": "length"})
	mains, err := m.CreateCategory(ctx, rid, CategoryInput{Name: "Mains"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.CreateCategory(ctx, rid, CategoryInput{Name: "mains"})
	wantFields(t, err, map[string]string{"name": "duplicate"})
	bfast, err := m.CreateCategory(ctx, rid, CategoryInput{Name: "Breakfast", Serves: &Window{From: "07:00", Until: "11:00"}})
	if err != nil {
		t.Fatal(err)
	}

	// Page is cached; edits must drop it.
	if _, err := svc.RestaurantPage(ctx, rid); err != nil {
		t.Fatal(err)
	}

	// Bad dish: one size, unknown allergen, bad add-on group.
	_, err = m.SaveItem(ctx, rid, nil, ItemInput{
		CategoryID: mains, Name: "Biryani", Allergens: []string{"plutonium"},
		Variants:    []VariantInput{{Name: "Half", PricePaise: 20000}},
		AddonGroups: []AddonGroupInput{{Name: "Extras", Min: 2, Max: 1, Addons: []AddonInput{{Name: "Egg", PricePaise: 2000}}}},
	})
	wantFields(t, err, map[string]string{"variants": "need_two", "allergens": "format", "addon_groups.0": "min_max"})

	in := ItemInput{
		CategoryID: mains, Name: "  Mutton   Biryani ", Description: "Kolkata style, with potato", SpiceLevel: 2,
		Allergens: []string{"dairy", "dairy"}, Calories: ptr(640), ProteinG: ptr(31), DietTags: []string{"low_oil"},
		Variants: []VariantInput{{Name: "Half", PricePaise: 22000}, {Name: "Full", PricePaise: 38000}},
		AddonGroups: []AddonGroupInput{{Name: "Extras", Min: 0, Max: 2, Addons: []AddonInput{
			{Name: "Egg", PricePaise: 2000, IsAvailable: true}, {Name: "Raita", PricePaise: 3000, IsVeg: true, IsAvailable: true},
		}}},
	}
	itemID, err := m.SaveItem(ctx, rid, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.RestaurantPage(ctx, rid)
	if err != nil {
		t.Fatal(err)
	}
	var got *MenuItem
	for _, c := range page.Menu {
		for i := range c.Items {
			if c.Items[i].ID == itemID {
				got = &c.Items[i]
			}
		}
	}
	if got == nil {
		t.Fatal("new dish not on the page (cache not dropped?)")
	}
	if *got.Calories != 640 || *got.ProteinG != 31 || len(got.DietTags) != 2 {
		t.Fatalf("nutrition: %+v", got.Nutrition)
	}
	if got.Name != "Mutton Biryani" || got.PricePaise != 22000 || len(got.Variants) != 2 || len(got.AddonGroups) != 1 || len(got.Allergens) != 1 {
		t.Fatalf("dish = %+v", got)
	}
	full := got.Variants[1].ID
	egg := got.AddonGroups[0].Addons[0].ID

	// A cart line priced before the edit still works after it: ids are kept.
	in.Variants = []VariantInput{{ID: &got.Variants[0].ID, Name: "Half", PricePaise: 23000}, {ID: &full, Name: "Full", PricePaise: 40000}}
	in.AddonGroups[0].ID = &got.AddonGroups[0].ID
	in.AddonGroups[0].Addons[0].ID = &egg
	in.AddonGroups[0].Addons = in.AddonGroups[0].Addons[:1]
	in.AddonGroups[0].Max = 1
	if _, err := m.SaveItem(ctx, rid, &itemID, in); err != nil {
		t.Fatal(err)
	}
	pc, err := svc.PriceLines(ctx, rid, []Choice{{ItemID: itemID, VariantID: &full, AddonIDs: []uuid.UUID{egg}}}, nil, PriceWhen{})
	if err != nil {
		t.Fatal(err)
	}
	if l := pc.Lines[0]; l.Problem != "" || l.UnitPricePaise != 42000 || !strings.Contains(l.Options, "Full") {
		t.Fatalf("line = %+v", l)
	}

	// Another dish's ids can't be hijacked.
	other, err := m.SaveItem(ctx, rid, nil, ItemInput{CategoryID: mains, Name: "Luchi", PricePaise: 6000, IsVeg: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveItem(ctx, rid, &other, ItemInput{CategoryID: mains, Name: "Luchi", IsVeg: true,
		Variants: []VariantInput{{ID: &full, Name: "A", PricePaise: 1}, {Name: "B", PricePaise: 2}}}); err == nil {
		t.Fatal("reused another dish's size id")
	}

	// Ordering, and a section with dishes can't be deleted.
	if err := m.OrderCategories(ctx, rid, []uuid.UUID{bfast, mains}); err != nil {
		t.Fatal(err)
	}
	if err := m.OrderItems(ctx, rid, mains, []uuid.UUID{other, itemID}); err != nil {
		t.Fatal(err)
	}
	page, _ = svc.RestaurantPage(ctx, rid)
	if page.Menu[0].ID != bfast || page.Menu[1].Items[0].ID != other {
		t.Fatalf("order not applied: %+v", page.Menu)
	}
	if err := m.DeleteCategory(ctx, rid, mains); !errorsIs(err, ErrConflict) {
		t.Fatalf("delete busy section: %v", err)
	}
	if err := m.DeleteCategory(ctx, rid, bfast); err != nil {
		t.Fatal(err)
	}

	// Photos: junk refused, real image shrunk and stored, replaced, removed.
	if _, err := m.SetPhoto(ctx, rid, itemID, []byte("not an image")); err == nil {
		t.Fatal("junk photo accepted")
	}
	url1, err := m.SetPhoto(ctx, rid, itemID, testPNG(t, 1600, 1200))
	if err != nil {
		t.Fatal(err)
	}
	key1 := strings.TrimPrefix(url1, "http://media.test/")
	b, err := media.Get(ctx, key1)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 800 {
		t.Fatalf("stored photo %v %+v", err, cfg)
	}
	url2, err := m.SetPhoto(ctx, rid, itemID, testPNG(t, 400, 400))
	if err != nil || url2 == url1 {
		t.Fatalf("replace photo: %v", err)
	}
	if _, err := media.Get(ctx, key1); err == nil {
		t.Fatal("old photo kept")
	}
	if err := m.DeleteItem(ctx, rid, itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Get(ctx, strings.TrimPrefix(url2, "http://media.test/")); err == nil {
		t.Fatal("photo of deleted dish kept")
	}
	if err := m.DeleteItem(ctx, rid, itemID); !errorsIs(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	// Someone else's restaurant: not found.
	if err := m.UpdateCategory(ctx, uuid.New(), mains, CategoryInput{Name: "X1"}); !errorsIs(err, ErrNotFound) {
		t.Fatalf("other restaurant: %v", err)
	}
}
