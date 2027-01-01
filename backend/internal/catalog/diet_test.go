package catalog

import (
	"slices"
	"testing"
)

func ptr(n int) *int { return &n }

func TestDietTagsMustFitTheDish(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ItemInput
		want []string
		bad  string
	}{
		{"vegan", ItemInput{IsVeg: true, DietTags: []string{"vegan"}}, []string{"vegan"}, ""},
		{"vegan with dairy", ItemInput{IsVeg: true, Allergens: []string{"dairy"}, DietTags: []string{"vegan"}}, nil, "conflict"},
		{"vegan with meat", ItemInput{DietTags: []string{"vegan"}}, nil, "conflict"},
		{"jain with egg", ItemInput{IsVeg: true, ContainsEgg: true, DietTags: []string{"jain"}}, nil, "conflict"},
		{"jain may have dairy, and has no onion or garlic", ItemInput{IsVeg: true, Allergens: []string{"dairy"}, DietTags: []string{"jain"}}, []string{"jain", "no_onion_garlic"}, ""},
		{"high protein follows from the grams", ItemInput{ProteinG: ptr(20)}, []string{"high_protein"}, ""},
		{"high protein can't be claimed without them", ItemInput{ProteinG: ptr(19), DietTags: []string{"high_protein", "low_oil"}}, []string{"low_oil"}, ""},
		{"unknown", ItemInput{DietTags: []string{"keto"}}, nil, "format"},
	} {
		bad := FieldErrors{}
		c.in.cleanDiet(bad)
		if bad["diet_tags"] != c.bad {
			t.Errorf("%s: problem %q, want %q", c.name, bad["diet_tags"], c.bad)
		} else if c.bad == "" && !slices.Equal(c.in.DietTags, c.want) {
			t.Errorf("%s: %v, want %v", c.name, c.in.DietTags, c.want)
		}
	}
	bad := FieldErrors{}
	in := ItemInput{Calories: ptr(5001), ProteinG: ptr(-1)}
	in.cleanDiet(bad)
	if bad["calories"] != "range" || bad["protein_g"] != "range" {
		t.Errorf("numbers out of range: %v", bad)
	}
}

func TestParseDiet(t *testing.T) {
	d, ok := ParseDiet("jain, light,veg,jain")
	if !ok || !slices.Equal(d.Tags, []string{"jain"}) || !d.Veg || d.MaxCalories != 500 || !d.on() {
		t.Fatalf("%+v %v", d, ok)
	}
	if d, ok := ParseDiet(""); !ok || d.on() {
		t.Fatalf("empty: %+v %v", d, ok)
	}
	if _, ok := ParseDiet("vegan,keto"); ok {
		t.Fatal("unknown diet accepted")
	}
}
