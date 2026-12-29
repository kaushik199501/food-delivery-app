package catalog

import (
	"slices"
	"strings"
)

// Healthy and diet filters (#39). A restaurant marks its dishes; the server
// refuses marks that the rest of the dish contradicts, so a filter can be
// trusted.

// Diet tags a dish can carry.
const (
	DietVegan         = "vegan"
	DietJain          = "jain" // no onion, garlic or root vegetables
	DietNoOnionGarlic = "no_onion_garlic"
	DietHighProtein   = "high_protein" // worked out from protein_g, never typed in
	DietLowOil        = "low_oil"
)

// Filters that are not tags.
const (
	dietVeg   = "veg"
	dietLight = "light"
)

const (
	highProteinG  = 20  // grams in a serving
	lightCalories = 500 // kcal in a serving
	maxCalories   = 5000
	maxProteinG   = 300
)

// DietTags in the order they are stored and shown.
var DietTags = []string{DietVegan, DietJain, DietNoOnionGarlic, DietHighProtein, DietLowOil}

// DietFilter narrows dishes. The zero value keeps everything.
type DietFilter struct {
	Tags        []string // the dish must carry all of them
	Veg         bool
	MaxCalories int32
}

func (d DietFilter) on() bool { return len(d.Tags) > 0 || d.Veg || d.MaxCalories > 0 }

// tags is never nil: SQL would read that as NULL, which matches nothing.
func (d DietFilter) tags() []string { return append([]string{}, d.Tags...) }

// ParseDiet reads a comma-separated list such as "jain,light"; false when a
// word in it is unknown.
func ParseDiet(s string) (DietFilter, bool) {
	d := DietFilter{Tags: []string{}}
	for _, w := range strings.Split(s, ",") {
		switch w = strings.TrimSpace(w); {
		case w == "":
		case w == dietVeg:
			d.Veg = true
		case w == dietLight:
			d.MaxCalories = lightCalories
		case !slices.Contains(DietTags, w):
			return DietFilter{}, false
		case !slices.Contains(d.Tags, w):
			d.Tags = append(d.Tags, w)
		}
	}
	return d, true
}

// cleanDiet checks the numbers and tags of a dish against the rest of it.
func (in *ItemInput) cleanDiet(bad FieldErrors) {
	if in.Calories != nil && (*in.Calories < 0 || *in.Calories > maxCalories) {
		bad["calories"] = "range"
	}
	if in.ProteinG != nil && (*in.ProteinG < 0 || *in.ProteinG > maxProteinG) {
		bad["protein_g"] = "range"
	}
	has := map[string]bool{}
	for _, t := range in.DietTags {
		if !slices.Contains(DietTags, t) {
			bad["diet_tags"] = "format"
			return
		}
		has[t] = true
	}
	contains := func(list ...string) bool {
		return slices.ContainsFunc(list, func(a string) bool { return slices.Contains(in.Allergens, a) })
	}
	notVeg := !in.IsVeg || in.ContainsEgg || contains("fish", "shellfish")
	if (has[DietVegan] && (notVeg || contains("dairy"))) || (has[DietJain] && notVeg) {
		bad["diet_tags"] = "conflict"
	}
	if has[DietJain] {
		has[DietNoOnionGarlic] = true
	}
	has[DietHighProtein] = in.ProteinG != nil && *in.ProteinG >= highProteinG
	in.DietTags = []string{}
	for _, t := range DietTags {
		if has[t] {
			in.DietTags = append(in.DietTags, t)
		}
	}
}
