package catalog

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2027, 1, 4, h, m, 0, 0, Kolkata) }
	breakfast := &Window{From: "07:00", Until: "11:30"}
	if !breakfast.Contains(at(7, 0)) || !breakfast.Contains(at(11, 29)) || breakfast.Contains(at(11, 30)) || breakfast.Contains(at(6, 59)) {
		t.Error("breakfast window")
	}
	late := &Window{From: "22:00", Until: "02:00"}
	if !late.Contains(at(23, 0)) || !late.Contains(at(1, 59)) || late.Contains(at(2, 0)) || late.Contains(at(12, 0)) {
		t.Error("window past midnight")
	}
	var none *Window
	if !none.Contains(at(3, 0)) {
		t.Error("no window means always")
	}
	if (&Window{From: "10:00", Until: "10:00"}).validate() == nil || (&Window{From: "25:00", Until: "10:00"}).validate() == nil {
		t.Error("bad windows accepted")
	}
}

func TestPriceChoice(t *testing.T) {
	now := time.Date(2027, 1, 4, 13, 0, 0, 0, Kolkata)
	half, full := Variant{ID: uuid.New(), Name: "Half", PricePaise: 18000}, Variant{ID: uuid.New(), Name: "Full", PricePaise: 32000}
	raita := Addon{ID: uuid.New(), Name: "Raita", PricePaise: 4000, IsVeg: true, IsAvailable: true}
	egg := Addon{ID: uuid.New(), Name: "Egg", PricePaise: 2000, IsVeg: false, IsAvailable: true}
	gone := Addon{ID: uuid.New(), Name: "Aloo", PricePaise: 1000, IsVeg: true, IsAvailable: false}
	biryani := &pricingItem{
		ID: uuid.New(), Name: "Veg Biryani", PricePaise: 18000, IsVeg: true, IsAvailable: true,
		Variants: []Variant{half, full},
		Groups: []AddonGroup{
			{ID: uuid.New(), Name: "Extras", Min: 0, Max: 2, Addons: []Addon{raita, egg, gone}},
		},
	}
	id := func(v Variant) *uuid.UUID { return &v.ID }

	got := priceChoice(biryani, Choice{ItemID: biryani.ID, VariantID: id(full), AddonIDs: []uuid.UUID{egg.ID, raita.ID}}, now)
	if got.Problem != "" || got.UnitPricePaise != 38000 || got.IsVeg || got.Options != "Full · Raita · Egg" {
		t.Fatalf("full with extras: %+v", got)
	}
	for name, c := range map[string]Choice{
		"no size":      {ItemID: biryani.ID},
		"unknown size": {ItemID: biryani.ID, VariantID: &raita.ID},
		"out of stock": {ItemID: biryani.ID, VariantID: id(half), AddonIDs: []uuid.UUID{gone.ID}},
		"too many":     {ItemID: biryani.ID, VariantID: id(half), AddonIDs: []uuid.UUID{raita.ID, egg.ID, gone.ID}},
		"other dish":   {ItemID: biryani.ID, VariantID: id(half), AddonIDs: []uuid.UUID{uuid.New()}},
		"picked twice": {ItemID: biryani.ID, VariantID: id(half), AddonIDs: []uuid.UUID{raita.ID, raita.ID}},
	} {
		if p := priceChoice(biryani, c, now).Problem; p != ProblemOptions {
			t.Errorf("%s: want options problem, got %q", name, p)
		}
	}

	// A required group.
	thali := &pricingItem{ID: uuid.New(), Name: "Thali", PricePaise: 25000, IsVeg: true, IsAvailable: true,
		Groups: []AddonGroup{{ID: uuid.New(), Name: "Bread", Min: 1, Max: 1, Addons: []Addon{raita}}}}
	if p := priceChoice(thali, Choice{ItemID: thali.ID}, now).Problem; p != ProblemOptions {
		t.Errorf("required group skipped: %q", p)
	}
	if p := priceChoice(thali, Choice{ItemID: thali.ID, VariantID: id(half), AddonIDs: []uuid.UUID{raita.ID}}, now).Problem; p != ProblemOptions {
		t.Errorf("size on a dish without sizes: %q", p)
	}
	if l := priceChoice(thali, Choice{ItemID: thali.ID, AddonIDs: []uuid.UUID{raita.ID}}, now); l.Problem != "" || l.UnitPricePaise != 29000 {
		t.Errorf("thali: %+v", l)
	}

	// Not served now, missing, out of stock.
	breakfast := &pricingItem{ID: uuid.New(), Name: "Luchi", PricePaise: 9000, IsAvailable: true, Window: &Window{From: "07:00", Until: "11:00"}}
	if p := priceChoice(breakfast, Choice{ItemID: breakfast.ID}, now).Problem; p != ProblemUnavailable {
		t.Errorf("breakfast at 1 pm: %q", p)
	}
	lunchCat := &pricingItem{ID: uuid.New(), Name: "Fish", PricePaise: 9000, IsAvailable: true, CatWindow: &Window{From: "19:00", Until: "23:00"}}
	if p := priceChoice(lunchCat, Choice{ItemID: lunchCat.ID}, now).Problem; p != ProblemUnavailable {
		t.Errorf("category not served: %q", p)
	}
	if p := priceChoice(nil, Choice{ItemID: uuid.New()}, now).Problem; p != ProblemUnavailable {
		t.Errorf("missing item: %q", p)
	}
}
