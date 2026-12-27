package catalog

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

func shop(name string, rating float64, count int32, km float64, eta int, costRupees int64, open, veg bool, cuisines ...string) NearbyRestaurant {
	return NearbyRestaurant{
		ListNearbyRestaurantsRow: catalogdb.ListNearbyRestaurantsRow{
			ID: uuid.New(), Name: name, Rating: rating, RatingCount: count, DistanceM: km * 1000,
			AvgCostForTwoPaise: costRupees * 100, IsPureVeg: veg, IsAcceptingOrders: true, Cuisines: cuisines,
		},
		OpenState:  OpenState{OpenNow: open},
		EtaMinutes: eta,
	}
}

func names(list []NearbyRestaurant) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = r.Name
	}
	return out
}

func TestRankOpenFirstThenSort(t *testing.T) {
	list := []NearbyRestaurant{
		shop("closed-best", 4.9, 5000, 0.5, 20, 500, false, false),
		shop("far-good", 4.6, 3000, 6, 45, 800, true, false),
		shop("near-ok", 4.0, 800, 1, 22, 300, true, true),
		shop("two-fives", 5.0, 2, 1, 22, 300, true, false), // few ratings: not top
	}
	rank(list, SortRelevance)
	if got := names(list); got[0] != "far-good" || got[3] != "closed-best" {
		t.Fatalf("relevance order %v", got)
	}
	rank(list, SortDistance)
	if got := names(list); got[0] != "near-ok" && got[0] != "two-fives" || got[3] != "closed-best" {
		t.Fatalf("distance order %v", got)
	}
	rank(list, SortCostHigh)
	if got := names(list); got[0] != "far-good" {
		t.Fatalf("cost high order %v", got)
	}
	rank(list, SortETA)
	if got := names(list); got[2] != "far-good" {
		t.Fatalf("eta order %v", got)
	}
}

func TestFilters(t *testing.T) {
	r := shop("x", 4.3, 100, 2, 28, 350, true, true, "bengali", "thali")
	cases := []struct {
		f    Filters
		keep bool
	}{
		{Filters{}, true},
		{Filters{MinRating: 4.5}, false},
		{Filters{MaxETA: 25}, false},
		{Filters{MaxETA: 30}, true},
		{Filters{MaxCostPaise: 300_00}, false},
		{Filters{PureVeg: true, Cuisine: "thali"}, true},
		{Filters{Cuisine: "chinese"}, false},
		{Filters{Cuisine: "Bengali"}, true},
	}
	for i, c := range cases {
		if c.f.keep(r) != c.keep {
			t.Errorf("case %d %+v: keep = %v", i, c.f, !c.keep)
		}
	}
	if f, ok := CollectionFilters(CollectionBudget); !ok || f.MaxCostPaise != 400_00 {
		t.Fatal("budget collection")
	}
}

func TestGroupDishesBestFirstAndCapped(t *testing.T) {
	open := shop("open", 4, 10, 1, 20, 300, true, false)
	closed := shop("closed", 4, 10, 1, 20, 300, false, false)
	byID := map[uuid.UUID]NearbyRestaurant{open.ID: open, closed.ID: closed}
	var hits []catalogdb.SearchDishesRow
	hits = append(hits, catalogdb.SearchDishesRow{ID: uuid.New(), RestaurantID: closed.ID, Name: "Best match"})
	for i := 0; i < 8; i++ {
		hits = append(hits, catalogdb.SearchDishesRow{ID: uuid.New(), RestaurantID: open.ID, Name: "Biryani"})
	}
	hits = append(hits, catalogdb.SearchDishesRow{ID: uuid.New(), RestaurantID: uuid.New(), Name: "Not nearby"})
	g := groupDishes(hits, byID)
	if len(g) != 2 || g[0].Restaurant.Name != "open" || len(g[0].Dishes) != maxDishesPerShop {
		t.Fatalf("groups = %+v", g)
	}
}

func TestCuisineCountsAndBannerWindow(t *testing.T) {
	c := countCuisines([]NearbyRestaurant{
		shop("a", 4, 1, 1, 20, 300, true, false, "bengali", "seafood"),
		shop("b", 4, 1, 1, 20, 300, true, false, "Bengali"),
		shop("c", 4, 1, 1, 20, 300, true, false, "chinese"),
	})
	if c[0] != (CuisineCount{"bengali", 2}) || len(c) != 3 {
		t.Fatalf("cuisines %v", c)
	}
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	if !(Banner{}).liveAt(now) || !(Banner{StartsAt: &past, EndsAt: &future}).liveAt(now) || (Banner{StartsAt: &future}).liveAt(now) || (Banner{EndsAt: &past}).liveAt(now) {
		t.Fatal("banner window")
	}
}

func TestPrefixQuery(t *testing.T) {
	for in, want := range map[string]string{
		"Mutton  biry":     "mutton:* & biry:*",
		"a'b|c & !d:*":     "a:* & b:* & c:* & d:*",
		"চিংড়ি মালাই":     "চিংড়ি:* & মালাই:*",
		"  ':!&|  ":        "",
		"egg roll (2 pcs)": "egg:* & roll:* & 2:* & pcs:*",
	} {
		if got := prefixQuery(in); got != want {
			t.Errorf("prefixQuery(%q) = %q, want %q", in, got, want)
		}
	}
}
