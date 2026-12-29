package catalog

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// Search and discovery (#20): filters and ranking on the restaurant list,
// dish search, and the home feed (banners, cuisines, collections).
//
// Everything starts from the same candidate set: restaurants within the
// radius (and the customer's zone), at most maxCandidates, fetched in a fixed
// number of queries. Filtering and ranking happen here, in memory, so adding
// a filter never adds a query.

const maxCandidates = 200

// Sort orders for the restaurant list.
const (
	SortRelevance = "relevance"
	SortDistance  = "distance"
	SortRating    = "rating"
	SortETA       = "eta"
	SortCostLow   = "cost_low"
	SortCostHigh  = "cost_high"
)

// SortOrders lists every accepted sort value.
var SortOrders = []string{SortRelevance, SortDistance, SortRating, SortETA, SortCostLow, SortCostHigh}

// Filters narrow and order the restaurant list. Zero values mean "any".
type Filters struct {
	MinRating    float64
	MaxETA       int
	MaxCostPaise int64
	PureVeg      bool
	Cuisine      string
	Sort         string
	// Diet keeps restaurants with at least one dish that fits.
	Diet DietFilter
}

func (f Filters) keep(r NearbyRestaurant) bool {
	switch {
	case f.MinRating > 0 && r.Rating < f.MinRating:
		return false
	case f.MaxETA > 0 && r.EtaMinutes > f.MaxETA:
		return false
	case f.MaxCostPaise > 0 && r.AvgCostForTwoPaise > f.MaxCostPaise:
		return false
	case f.PureVeg && !r.IsPureVeg:
		return false
	case f.Cuisine != "" && !slices.ContainsFunc(r.Cuisines, func(c string) bool { return strings.EqualFold(c, f.Cuisine) }):
		return false
	}
	return true
}

// relevance blends rating and distance. Ratings from few people are pulled
// towards an average (3.8 as if from 20 people), so a 5.0 from two customers
// doesn't beat a 4.5 from two thousand. Each km away costs 0.1.
func relevance(r NearbyRestaurant) float64 {
	n := float64(r.RatingCount)
	rating := (r.Rating*n + 3.8*20) / (n + 20)
	return rating - 0.1*r.DistanceM/1000
}

// rank orders restaurants: open ones first, then by the chosen sort, then by
// distance so the order is stable.
func rank(list []NearbyRestaurant, by string) {
	key := func(r NearbyRestaurant) float64 {
		switch by {
		case SortDistance:
			return r.DistanceM
		case SortRating:
			return -r.Rating
		case SortETA:
			return float64(r.EtaMinutes)
		case SortCostLow:
			return float64(r.AvgCostForTwoPaise)
		case SortCostHigh:
			return -float64(r.AvgCostForTwoPaise)
		default:
			return -relevance(r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.orderable() != b.orderable() {
			return a.orderable()
		}
		if ka, kb := key(a), key(b); ka != kb {
			return ka < kb
		}
		return a.DistanceM < b.DistanceM
	})
}

func (r NearbyRestaurant) orderable() bool { return r.OpenNow && r.IsAcceptingOrders }

// candidates are the restaurants a customer at lat/lng could order from,
// decorated with open state and ETA. query (optional) narrows by name or
// cuisine with the trigram index.
func (s *Service) candidates(ctx context.Context, lat, lng, radius float64, query string, limit int32) ([]NearbyRestaurant, ZoneInfo, error) {
	zone, err := s.ZoneAt(ctx, lat, lng)
	if err != nil || zone.Status == ZoneOutside {
		return []NearbyRestaurant{}, zone, err
	}
	arg := catalogdb.ListNearbyRestaurantsParams{Lat: lat, Lng: lng, RadiusM: radius, MaxResults: limit}
	if query != "" {
		arg.Query = pgtype.Text{String: query, Valid: true}
	}
	if zone.ID != nil {
		arg.ZoneID = pgtype.UUID{Bytes: *zone.ID, Valid: true}
	}
	rows, err := s.q.ListNearbyRestaurants(ctx, arg)
	if err != nil || len(rows) == 0 {
		return []NearbyRestaurant{}, zone, err
	}
	out, err := s.decorate(ctx, rows, zone)
	return out, zone, err
}

// decorate adds each restaurant's open state and ETA, in one more query.
func (s *Service) decorate(ctx context.Context, rows []catalogdb.ListNearbyRestaurantsRow, zone ZoneInfo) ([]NearbyRestaurant, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	hours, err := s.q.ListHours(ctx, ids)
	if err != nil {
		return nil, err
	}
	slots, now := slotsFromRows(hours), s.now()
	out := make([]NearbyRestaurant, 0, len(rows))
	for _, r := range rows {
		out = append(out, NearbyRestaurant{
			ListNearbyRestaurantsRow: r,
			OpenState:                OpenAt(slots[r.ID], now),
			EtaMinutes:               geo.ETAMinutes(int(r.PrepTimeMinutes+r.BusyMinutes), int(r.DistanceM)) + zone.DelayMinutes,
		})
	}
	return out, nil
}

// ---------- Dish search ----------

// DishHit is one dish found by search.
type DishHit struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	PricePaise  int64     `json:"price_paise"`
	IsVeg       bool      `json:"is_veg"`
	IsAvailable bool      `json:"is_available"`
	ImageURL    string    `json:"image_url"`
	// HasOptions: sizes or add-ons, so adding it opens the customise sheet.
	HasOptions bool `json:"has_options"`
	Nutrition
}

// DishGroup is the dishes found at one restaurant.
type DishGroup struct {
	Restaurant NearbyRestaurant `json:"restaurant"`
	Dishes     []DishHit        `json:"dishes"`
}

// SearchResult answers a search box query.
type SearchResult struct {
	Query       string             `json:"query"`
	Restaurants []NearbyRestaurant `json:"restaurants"`
	Dishes      []DishGroup        `json:"dishes"`
	Zone        ZoneInfo           `json:"zone"`
	// Ads are paid places among what was found (#46), to show marked as such.
	Ads []Ad `json:"ads"`
}

const (
	maxDishHits      = 80
	maxDishGroups    = 20
	maxDishesPerShop = 5
)

// withDiet says which restaurants have a dish that fits, in one query.
func (s *Service) withDiet(ctx context.Context, list []NearbyRestaurant, d DietFilter) (func(uuid.UUID) bool, error) {
	if !d.on() || len(list) == 0 {
		return func(uuid.UUID) bool { return true }, nil
	}
	ids := make([]uuid.UUID, len(list))
	for i, r := range list {
		ids[i] = r.ID
	}
	rows, err := s.q.RestaurantsWithDiet(ctx, catalogdb.RestaurantsWithDietParams{RestaurantIds: ids, Diet: d.tags(), OnlyVeg: d.Veg, MaxCalories: d.MaxCalories})
	return func(id uuid.UUID) bool { return slices.Contains(rows, id) }, err
}

// Search finds restaurants (name or cuisine) and dishes (words, partial
// words, near spellings) near the customer. With a diet filter only dishes
// that fit; then query may be empty, which lists every such dish nearby.
// At most seven queries whatever the size.
func (s *Service) Search(ctx context.Context, lat, lng float64, query string, diet DietFilter) (SearchResult, error) {
	out := SearchResult{Query: query, Restaurants: []NearbyRestaurant{}, Dishes: []DishGroup{}, Ads: []Ad{}}
	all, zone, err := s.candidates(ctx, lat, lng, defaultRadiusM, "", maxCandidates)
	out.Zone = zone
	if err != nil || len(all) == 0 {
		return out, err
	}
	byID := make(map[uuid.UUID]NearbyRestaurant, len(all))
	ids := make([]uuid.UUID, len(all))
	for i, r := range all {
		byID[r.ID], ids[i] = r, r.ID
	}

	if query == "" {
		if !diet.on() {
			return out, nil
		}
		hits, err := s.searchDishes(ctx, ids, query, "", diet)
		if err != nil {
			return out, err
		}
		out.Dishes = groupDishes(hits, byID)
		sort.SliceStable(out.Dishes, func(i, j int) bool {
			a, b := out.Dishes[i].Restaurant, out.Dishes[j].Restaurant
			if a.orderable() != b.orderable() {
				return a.orderable()
			}
			return relevance(a) > relevance(b)
		})
		out.Ads = s.ads.searchAds(ctx, out)
		return out, nil
	}

	// Restaurants by name or cuisine. The zone filter already ran above, so
	// keep only ones in the candidate set (they carry open state and ETA).
	rows, err := s.q.ListNearbyRestaurants(ctx, catalogdb.ListNearbyRestaurantsParams{
		Lat: lat, Lng: lng, RadiusM: defaultRadiusM, MaxResults: 30, Query: pgtype.Text{String: query, Valid: true},
	})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		if c, ok := byID[r.ID]; ok {
			out.Restaurants = append(out.Restaurants, c)
		}
	}
	fits, err := s.withDiet(ctx, out.Restaurants, diet)
	if err != nil {
		return out, err
	}
	out.Restaurants = slices.DeleteFunc(out.Restaurants, func(r NearbyRestaurant) bool { return !fits(r.ID) })
	rank(out.Restaurants, SortRelevance)

	words := prefixQuery(query)
	if words == "" {
		out.Ads = s.ads.searchAds(ctx, out)
		return out, nil
	}
	hits, err := s.searchDishes(ctx, ids, query, words, diet)
	if err != nil {
		return out, err
	}
	out.Dishes = groupDishes(hits, byID)
	out.Ads = s.ads.searchAds(ctx, out)
	return out, nil
}

func (s *Service) searchDishes(ctx context.Context, restaurants []uuid.UUID, query, words string, d DietFilter) ([]catalogdb.SearchDishesRow, error) {
	return s.q.SearchDishes(ctx, catalogdb.SearchDishesParams{
		Query: query, Words: words, RestaurantIds: restaurants, PerRestaurant: maxDishesPerShop, MaxResults: maxDishHits,
		Diet: d.tags(), OnlyVeg: d.Veg, MaxCalories: d.MaxCalories,
	})
}

// prefixQuery turns typed text into a safe tsquery where every word may be
// the start of a longer one: "mutton biry" → "mutton:* & biry:*". Only
// letters, marks (Bengali and Hindi vowel signs) and digits are kept, so
// nothing typed can break the query syntax.
func prefixQuery(s string) string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	}) {
		words = append(words, w+":*")
		if len(words) == 6 {
			break
		}
	}
	return strings.Join(words, " & ")
}

// groupDishes keeps the best-scoring order: a restaurant's place is set by
// its best dish, orderable restaurants first.
func groupDishes(hits []catalogdb.SearchDishesRow, byID map[uuid.UUID]NearbyRestaurant) []DishGroup {
	groups := []DishGroup{}
	at := map[uuid.UUID]int{}
	for _, h := range hits {
		i, ok := at[h.RestaurantID]
		if !ok {
			r, known := byID[h.RestaurantID]
			if !known || len(groups) == maxDishGroups {
				continue
			}
			i = len(groups)
			at[h.RestaurantID] = i
			groups = append(groups, DishGroup{Restaurant: r})
		}
		if len(groups[i].Dishes) < maxDishesPerShop {
			groups[i].Dishes = append(groups[i].Dishes, DishHit{
				ID: h.ID, Name: h.Name, Description: h.Description, PricePaise: h.PricePaise, IsVeg: h.IsVeg,
				IsAvailable: h.IsAvailable, ImageURL: h.ImageUrl, HasOptions: h.HasOptions,
				Nutrition: nutrition(h.Calories, h.ProteinG, h.DietTags),
			})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return groups[i].Restaurant.orderable() && !groups[j].Restaurant.orderable()
	})
	return groups
}

// ---------- Home feed ----------

// Banner is a promotion on the home screen. A tap opens its target.
type Banner struct {
	ID         uuid.UUID  `json:"id"`
	Title      string     `json:"title"`
	Subtitle   string     `json:"subtitle"`
	ImageURL   string     `json:"image_url"`
	TargetKind string     `json:"target_kind"`
	Target     string     `json:"target"`
	StartsAt   *time.Time `json:"starts_at"`
	EndsAt     *time.Time `json:"ends_at"`
}

func (b Banner) liveAt(t time.Time) bool {
	return (b.StartsAt == nil || !t.Before(*b.StartsAt)) && (b.EndsAt == nil || t.Before(*b.EndsAt))
}

// Collections the home feed can show. Keys are stable (banners point at them);
// the apps translate the titles.
const (
	CollectionTopRated = "top_rated"
	CollectionFast     = "fast"
	CollectionPureVeg  = "pure_veg"
	CollectionBudget   = "budget"
)

// Collections in the order the home feed shows them.
var Collections = []string{CollectionTopRated, CollectionFast, CollectionPureVeg, CollectionBudget}

// collectionFilters says what each collection holds and how it is sorted.
var collectionFilters = map[string]Filters{
	CollectionTopRated: {MinRating: 4.2, Sort: SortRating},
	CollectionFast:     {MaxETA: 30, Sort: SortETA},
	CollectionPureVeg:  {PureVeg: true},
	CollectionBudget:   {MaxCostPaise: 400_00, Sort: SortCostLow},
}

// CollectionFilters returns the filters behind a collection key.
func CollectionFilters(key string) (Filters, bool) {
	f, ok := collectionFilters[key]
	return f, ok
}

// Collection is one row of the home feed.
type Collection struct {
	Key         string             `json:"key"`
	Restaurants []NearbyRestaurant `json:"restaurants"`
}

// CuisineCount is a cuisine chip with how many nearby restaurants serve it.
type CuisineCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// HomeFeed is everything above the full restaurant list on the home screen.
type HomeFeed struct {
	Zone        ZoneInfo       `json:"zone"`
	Banners     []Banner       `json:"banners"`
	Cuisines    []CuisineCount `json:"cuisines"`
	Collections []Collection   `json:"collections"`
	Ads         []Ad           `json:"ads"` // paid places (#46), to show marked as such
}

const (
	homeRowSize     = 10
	homeMinRow      = 2
	homeMaxCuisines = 12
	bannersKey      = "catalog:banners:v1"
	bannersTTL      = time.Minute
)

// Home builds the feed from the nearby candidates and the cached banners.
func (s *Service) Home(ctx context.Context, lat, lng float64) (HomeFeed, error) {
	all, zone, err := s.candidates(ctx, lat, lng, defaultRadiusM, "", maxCandidates)
	feed := HomeFeed{Zone: zone, Banners: []Banner{}, Cuisines: []CuisineCount{}, Collections: []Collection{}, Ads: []Ad{}}
	if err != nil || len(all) == 0 {
		return feed, err
	}
	feed.Cuisines = countCuisines(all)
	feed.Ads = s.ads.homeAds(ctx, all)
	for _, key := range Collections {
		f := collectionFilters[key]
		var row []NearbyRestaurant
		for _, r := range all {
			if f.keep(r) {
				row = append(row, r)
			}
		}
		if len(row) < homeMinRow {
			continue
		}
		rank(row, f.Sort)
		feed.Collections = append(feed.Collections, Collection{Key: key, Restaurants: row[:min(len(row), homeRowSize)]})
	}

	banners, err := s.liveBanners(ctx)
	if err != nil {
		return feed, err
	}
	near := map[string]bool{}
	for _, r := range all {
		near[r.ID.String()] = true
	}
	now := s.now()
	for _, b := range banners {
		// A banner for a restaurant that doesn't deliver here would lead nowhere.
		if b.liveAt(now) && (b.TargetKind != "restaurant" || near[b.Target]) {
			feed.Banners = append(feed.Banners, b)
		}
	}
	return feed, nil
}

func countCuisines(all []NearbyRestaurant) []CuisineCount {
	n := map[string]int{}
	for _, r := range all {
		for _, c := range r.Cuisines {
			n[strings.ToLower(strings.TrimSpace(c))]++
		}
	}
	out := make([]CuisineCount, 0, len(n))
	for name, c := range n {
		out = append(out, CuisineCount{Name: name, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out[:min(len(out), homeMaxCuisines)]
}

// liveBanners are the active banners, cached for a minute (they change
// rarely); the date window is checked by the caller.
func (s *Service) liveBanners(ctx context.Context) ([]Banner, error) {
	var out []Banner
	if err := cache.GetJSON(ctx, s.cache, bannersKey, &out); err == nil {
		return out, nil
	} else if !errors.Is(err, cache.ErrMiss) {
		s.log.Warn("catalog: banner cache read", "err", err)
	}
	rows, err := s.q.ListLiveBanners(ctx)
	if err != nil {
		return nil, err
	}
	out = make([]Banner, len(rows))
	for i, r := range rows {
		out[i] = Banner{ID: r.ID, Title: r.Title, Subtitle: r.Subtitle, ImageURL: r.ImageUrl, TargetKind: r.TargetKind,
			Target: r.Target, StartsAt: tsPtr(r.StartsAt), EndsAt: tsPtr(r.EndsAt)}
	}
	if err := cache.SetJSON(ctx, s.cache, bannersKey, out, bannersTTL); err != nil {
		s.log.Warn("catalog: banner cache write", "err", err)
	}
	return out, nil
}

// InvalidateBanners drops the cached banner list after an admin edit.
func (s *Service) InvalidateBanners(ctx context.Context) error {
	return s.cache.Delete(ctx, bannersKey)
}
