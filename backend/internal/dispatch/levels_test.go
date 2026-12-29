package dispatch

import "testing"

func TestLevelRules(t *testing.T) {
	r := DefaultLevelRules()
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*LevelRules){
		"gold easier than silver": func(r *LevelRules) { r.GoldTrips = r.SilverTrips - 1 },
		"gold gives less":         func(r *LevelRules) { r.GoldBonusPct = 0 },
		"rating over 5":           func(r *LevelRules) { r.GoldRating = 5.1 },
		"no trips":                func(r *LevelRules) { r.SilverTrips = 0 },
	} {
		bad := r
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, c := range []struct {
		trips, ratings, accepted, refused, taken int32
		rating                                   float64
		want                                     string
	}{
		{59, 50, 60, 0, 0, 5, LevelBronze},    // one trip short
		{60, 50, 60, 40, 0, 4.4, LevelSilver}, // exactly silver
		{60, 50, 60, 42, 0, 4.4, LevelBronze}, // refuses too many
		{150, 50, 150, 50, 0, 4.7, LevelGold},
		{150, 50, 150, 50, 0, 4.6, LevelSilver}, // stars hold gold back
		{150, 4, 150, 50, 0, 1, LevelGold},      // too few ratings to count
		{100, 50, 100, 0, 6, 5, LevelBronze},    // trips taken away
	} {
		if got := r.Level(statsOf(c.trips, c.ratings, c.accepted, c.refused, c.taken, c.rating)); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
	if withBonus(10000, 0) != 10000 || withBonus(10000, 20) != 12000 || withBonus(2500, 10) != 2800 {
		t.Error("bonus is in whole rupees")
	}
}
