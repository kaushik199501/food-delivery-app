// Package catalog serves restaurants and their menus to the customer app.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// ErrNotFound is returned when a restaurant does not exist.
var ErrNotFound = errors.New("catalog: not found")

// Querier is the subset of the generated queries the service uses.
type Querier interface {
	ListNearbyRestaurants(ctx context.Context, arg catalogdb.ListNearbyRestaurantsParams) ([]catalogdb.ListNearbyRestaurantsRow, error)
	GetRestaurant(ctx context.Context, id uuid.UUID) (catalogdb.GetRestaurantRow, error)
	ListMenuCategories(ctx context.Context, restaurantID uuid.UUID) ([]catalogdb.ListMenuCategoriesRow, error)
	ListMenuItems(ctx context.Context, restaurantID uuid.UUID) ([]catalogdb.ListMenuItemsRow, error)
	ListMenuItemsByIDs(ctx context.Context, arg catalogdb.ListMenuItemsByIDsParams) ([]catalogdb.ListMenuItemsByIDsRow, error)
	SetRestaurantAccepting(ctx context.Context, arg catalogdb.SetRestaurantAcceptingParams) (int64, error)
	SetMenuItemAvailable(ctx context.Context, arg catalogdb.SetMenuItemAvailableParams) (int64, error)
	AdminListRestaurants(ctx context.Context, arg catalogdb.AdminListRestaurantsParams) ([]catalogdb.AdminListRestaurantsRow, error)
	// Zones and hours (#17)
	CountZones(ctx context.Context) (int64, error)
	ZoneAt(ctx context.Context, arg catalogdb.ZoneAtParams) (catalogdb.ZoneAtRow, error)
	RestaurantInZone(ctx context.Context, arg catalogdb.RestaurantInZoneParams) (bool, error)
	ListZones(ctx context.Context) ([]catalogdb.ListZonesRow, error)
	CreateZone(ctx context.Context, arg catalogdb.CreateZoneParams) (uuid.UUID, error)
	UpdateZone(ctx context.Context, arg catalogdb.UpdateZoneParams) (int64, error)
	PauseZone(ctx context.Context, arg catalogdb.PauseZoneParams) (int64, error)
	SetZoneDelay(ctx context.Context, arg catalogdb.SetZoneDelayParams) (int64, error)
	SetZoneIncident(ctx context.Context, arg catalogdb.SetZoneIncidentParams) (int64, error)
	SetRestaurantBusy(ctx context.Context, arg catalogdb.SetRestaurantBusyParams) (int64, error)
	DeleteZone(ctx context.Context, id uuid.UUID) (int64, error)
	ListHours(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogRestaurantHour, error)
	ReplaceHours(ctx context.Context, arg catalogdb.ReplaceHoursParams) error
	ValidShape(ctx context.Context, geojson string) (bool, error)
	// Settlements (#25)
	RestaurantBilling(ctx context.Context, ids []uuid.UUID) ([]catalogdb.RestaurantBillingRow, error)
	// Menu depth (#19)
	ListVariantsForRestaurant(ctx context.Context, restaurantID uuid.UUID) ([]catalogdb.CatalogMenuVariant, error)
	ListAddonGroupsForRestaurant(ctx context.Context, restaurantID uuid.UUID) ([]catalogdb.CatalogAddonGroup, error)
	ListAddonsForRestaurant(ctx context.Context, restaurantID uuid.UUID) ([]catalogdb.CatalogAddon, error)
	ListVariantsByItems(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogMenuVariant, error)
	ListAddonGroupsByItems(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogAddonGroup, error)
	ListAddonsByItems(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogAddon, error)
	// Search and discovery (#20)
	SearchDishes(ctx context.Context, arg catalogdb.SearchDishesParams) ([]catalogdb.SearchDishesRow, error)
	RestaurantsWithDiet(ctx context.Context, arg catalogdb.RestaurantsWithDietParams) ([]uuid.UUID, error)
	ListLiveBanners(ctx context.Context) ([]catalogdb.ListLiveBannersRow, error)
	// Pickup (#36)
	SetRestaurantPickup(ctx context.Context, arg catalogdb.SetRestaurantPickupParams) (int64, error)
	// Ratings (#28)
	SetRestaurantRating(ctx context.Context, arg catalogdb.SetRestaurantRatingParams) (int64, error)
}

// Service holds catalog business logic.
type Service struct {
	q       Querier
	cache   cache.Cache
	menuTTL time.Duration
	log     *slog.Logger
	zoning  zoning
	now     func() time.Time
	ads     *Ads // sponsored listings (#46); nil = none
}

// NewService wires a Service. menuTTL controls how long a restaurant page is cached.
func NewService(q Querier, c cache.Cache, menuTTL time.Duration, log *slog.Logger) *Service {
	return &Service{q: q, cache: c, menuTTL: menuTTL, log: log, now: time.Now}
}

// NearbyParams filters the restaurant list.
type NearbyParams struct {
	Lat, Lng float64
	RadiusM  float64
	Query    string
	Limit    int32
	Filters
}

// Nearby lists restaurants around a point with open/closed and delivery
// time, filtered and ranked (open first; relevance by default). With zones
// set up, only restaurants in the customer's zone are listed. Three to four
// queries whatever the list length. Not cached: results depend on the
// customer's exact location and the time.
func (s *Service) Nearby(ctx context.Context, p NearbyParams) (NearbyResult, error) {
	all, zone, err := s.candidates(ctx, p.Lat, p.Lng, p.RadiusM, p.Query, maxCandidates)
	out := NearbyResult{Restaurants: []NearbyRestaurant{}, Zone: zone}
	if err != nil {
		return out, err
	}
	fits, err := s.withDiet(ctx, all, p.Diet)
	if err != nil {
		return out, err
	}
	for _, r := range all {
		if p.keep(r) && fits(r.ID) {
			out.Restaurants = append(out.Restaurants, r)
		}
	}
	out.Total = len(out.Restaurants)
	rank(out.Restaurants, p.Sort)
	if int32(len(out.Restaurants)) > p.Limit {
		out.Restaurants = out.Restaurants[:p.Limit]
	}
	return out, nil
}

// Nutrition is what the restaurant says about a serving; nil = not stated.
type Nutrition struct {
	Calories *int     `json:"calories"`
	ProteinG *int     `json:"protein_g"`
	DietTags []string `json:"diet_tags"`
}

func nutrition(kcal pgtype.Int4, protein pgtype.Int2, tags []string) Nutrition {
	n := Nutrition{DietTags: tags}
	if kcal.Valid {
		v := int(kcal.Int32)
		n.Calories = &v
	}
	if protein.Valid {
		v := int(protein.Int16)
		n.ProteinG = &v
	}
	if n.DietTags == nil {
		n.DietTags = []string{}
	}
	return n
}

// MenuItem is one dish. Prices are integer paise.
type MenuItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	PricePaise  int64     `json:"price_paise"`
	IsVeg       bool      `json:"is_veg"`
	IsAvailable bool      `json:"is_available"`
	ImageURL    string    `json:"image_url"`
	ContainsEgg bool      `json:"contains_egg"`
	SpiceLevel  int       `json:"spice_level"` // 0 none, 1 mild, 2 medium, 3 hot
	Allergens   []string  `json:"allergens"`
	Nutrition
	// Serves limits the dish to a time of day; nil = whenever the restaurant is open.
	Serves      *Window      `json:"serves"`
	Variants    []Variant    `json:"variants"`
	AddonGroups []AddonGroup `json:"addon_groups"`
	// Worked out per request from Serves and the category's Serves.
	ServedNow bool `json:"served_now"`
}

// MenuCategory groups items for display.
type MenuCategory struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Serves    *Window    `json:"serves"`
	ServedNow bool       `json:"served_now"`
	Items     []MenuItem `json:"items"`
}

// RestaurantPage is everything the restaurant screen needs in one response.
type RestaurantPage struct {
	Restaurant catalogdb.GetRestaurantRow `json:"restaurant"`
	Menu       []MenuCategory             `json:"menu"`
	Hours      []Slot                     `json:"hours"`
	// Worked out per request from Hours (the rest of the page is cached).
	Open OpenState `json:"open"`
}

// PageKey is the cache key of a restaurant page; seed clears it after rewriting menus.
func PageKey(id uuid.UUID) string { return "catalog:restaurant-page:v4:" + id.String() }

// stamp fills in what depends on the time: open now, and which dishes are served now.
func (p *RestaurantPage) stamp(now time.Time) {
	p.Open = OpenAt(p.Hours, now)
	for i := range p.Menu {
		c := &p.Menu[i]
		c.ServedNow = c.Serves.Contains(now)
		for j := range c.Items {
			c.Items[j].ServedNow = c.ServedNow && c.Items[j].Serves.Contains(now)
		}
	}
}

// RestaurantPage returns a restaurant with its full menu. Menus change rarely,
// so the page is cached; it is built with seven queries however many
// categories the menu has.
func (s *Service) RestaurantPage(ctx context.Context, id uuid.UUID) (RestaurantPage, error) {
	var page RestaurantPage
	key := PageKey(id)
	if err := cache.GetJSON(ctx, s.cache, key, &page); err == nil {
		page.stamp(s.now())
		return page, nil
	} else if !errors.Is(err, cache.ErrMiss) {
		s.log.Warn("catalog: cache read failed", "err", err) // fall through to the database
	}

	r, err := s.q.GetRestaurant(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return page, ErrNotFound
	}
	if err != nil {
		return page, fmt.Errorf("get restaurant: %w", err)
	}
	cats, err := s.q.ListMenuCategories(ctx, id)
	if err != nil {
		return page, fmt.Errorf("list categories: %w", err)
	}
	items, err := s.q.ListMenuItems(ctx, id)
	if err != nil {
		return page, fmt.Errorf("list items: %w", err)
	}
	hours, err := s.q.ListHours(ctx, []uuid.UUID{id})
	if err != nil {
		return page, fmt.Errorf("list hours: %w", err)
	}
	vs, err := s.q.ListVariantsForRestaurant(ctx, id)
	if err != nil {
		return page, fmt.Errorf("list variants: %w", err)
	}
	gs, err := s.q.ListAddonGroupsForRestaurant(ctx, id)
	if err != nil {
		return page, fmt.Errorf("list addon groups: %w", err)
	}
	as, err := s.q.ListAddonsForRestaurant(ctx, id)
	if err != nil {
		return page, fmt.Errorf("list addons: %w", err)
	}
	page = RestaurantPage{Restaurant: r, Menu: groupMenu(cats, items, buildExtras(vs, gs, as)), Hours: slotsFromRows(hours)[id]}
	if page.Hours == nil {
		page.Hours = []Slot{}
	}

	if err := cache.SetJSON(ctx, s.cache, key, page, s.menuTTL); err != nil {
		s.log.Warn("catalog: cache write failed", "err", err)
	}
	page.stamp(s.now())
	return page, nil
}

// SetAccepting opens or pauses a restaurant for new orders and drops its
// cached page so customers see the change at once.
func (s *Service) SetAccepting(ctx context.Context, id uuid.UUID, accepting bool) error {
	n, err := s.q.SetRestaurantAccepting(ctx, catalogdb.SetRestaurantAcceptingParams{Accepting: accepting, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.InvalidateRestaurant(ctx, id)
}

// SetItemAvailable marks a dish in or out of stock.
func (s *Service) SetItemAvailable(ctx context.Context, restaurantID, itemID uuid.UUID, available bool) error {
	n, err := s.q.SetMenuItemAvailable(ctx, catalogdb.SetMenuItemAvailableParams{Available: available, ID: itemID, RestaurantID: restaurantID})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.InvalidateRestaurant(ctx, restaurantID)
}

// InvalidateRestaurant drops the cached page; call it after any menu edit.
func (s *Service) InvalidateRestaurant(ctx context.Context, id uuid.UUID) error {
	return s.cache.Delete(ctx, PageKey(id))
}

// groupMenu attaches items to their categories in memory, keeping category order.
// Empty categories are left out.
func groupMenu(cats []catalogdb.ListMenuCategoriesRow, items []catalogdb.ListMenuItemsRow, x menuExtras) []MenuCategory {
	byCat := make(map[uuid.UUID][]MenuItem, len(cats))
	for _, it := range items {
		m := MenuItem{
			ID: it.ID, Name: it.Name, Description: it.Description, PricePaise: it.PricePaise,
			IsVeg: it.IsVeg, IsAvailable: it.IsAvailable, ImageURL: it.ImageUrl,
			ContainsEgg: it.ContainsEgg, SpiceLevel: int(it.SpiceLevel), Allergens: it.Allergens,
			Nutrition: nutrition(it.Calories, it.ProteinG, it.DietTags),
			Serves:    windowOf(it.AvailableFrom, it.AvailableUntil),
			Variants:  x.variants[it.ID], AddonGroups: x.groups[it.ID],
		}
		if m.Allergens == nil {
			m.Allergens = []string{}
		}
		if m.Variants == nil {
			m.Variants = []Variant{}
		}
		if m.AddonGroups == nil {
			m.AddonGroups = []AddonGroup{}
		}
		byCat[it.CategoryID] = append(byCat[it.CategoryID], m)
	}
	out := make([]MenuCategory, 0, len(cats))
	for _, c := range cats {
		its := byCat[c.ID]
		if its == nil {
			its = []MenuItem{}
		}
		// Empty categories are kept so the menu editor can fill them; the
		// customer app skips them.
		out = append(out, MenuCategory{ID: c.ID, Name: c.Name, Serves: windowOf(c.AvailableFrom, c.AvailableUntil), Items: its})
	}
	return out
}

// PriceCheck is what the order service needs to price a cart.
type PriceCheck struct {
	Restaurant catalogdb.GetRestaurantRow `json:"restaurant"`
	// Lines are the cart lines priced in the order sent.
	Lines []PricedLine `json:"lines"`
	// Set when the caller sent the delivery point.
	Serviceability *Serviceability `json:"serviceability,omitempty"`
}

// PriceWhen says how and when an order should reach the customer. The zero
// value is a delivery as soon as possible.
type PriceWhen struct {
	// At is the start of the slot the customer picked (#35); nil = now.
	At *time.Time
	// Pickup orders are collected at the counter: zones don't matter.
	Pickup bool
}

// PriceLines prices cart lines with their sizes and add-ons, checks each dish
// is in stock and served when it would be cooked, and (with a delivery point
// or for pickup) whether the restaurant can fulfil the order then. Four menu
// queries whatever the cart size.
func (s *Service) PriceLines(ctx context.Context, restaurantID uuid.UUID, choices []Choice, to *geo.Point, when PriceWhen) (PriceCheck, error) {
	r, err := s.q.GetRestaurant(ctx, restaurantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PriceCheck{}, ErrNotFound
	}
	if err != nil {
		return PriceCheck{}, err
	}
	ids := make([]uuid.UUID, 0, len(choices))
	for _, c := range choices {
		ids = append(ids, c.ItemID)
	}
	items, err := s.q.ListMenuItemsByIDs(ctx, catalogdb.ListMenuItemsByIDsParams{RestaurantID: restaurantID, Ids: ids})
	if err != nil {
		return PriceCheck{}, err
	}
	// Only this restaurant's items: sizes and add-ons of other items never load.
	own := make([]uuid.UUID, len(items))
	for i, it := range items {
		own[i] = it.ID
	}
	vs, err := s.q.ListVariantsByItems(ctx, own)
	if err != nil {
		return PriceCheck{}, err
	}
	gs, err := s.q.ListAddonGroupsByItems(ctx, own)
	if err != nil {
		return PriceCheck{}, err
	}
	as, err := s.q.ListAddonsByItems(ctx, own)
	if err != nil {
		return PriceCheck{}, err
	}
	x := buildExtras(vs, gs, as)
	byID := make(map[uuid.UUID]*pricingItem, len(items))
	for _, it := range items {
		byID[it.ID] = &pricingItem{
			ID: it.ID, Name: it.Name, PricePaise: it.PricePaise, IsVeg: it.IsVeg, IsAvailable: it.IsAvailable,
			Window: windowOf(it.AvailableFrom, it.AvailableUntil), CatWindow: windowOf(it.CategoryFrom, it.CategoryUntil),
			Variants: x.variants[it.ID], Groups: x.groups[it.ID],
		}
	}
	now := s.now()
	cook := now // when the kitchen would start
	if when.At != nil {
		cook = when.At.Add(-time.Duration(leadMinutes(r, to, when.Pickup)) * time.Minute)
	}
	lines := make([]PricedLine, len(choices))
	for i, c := range choices {
		lines[i] = priceChoice(byID[c.ItemID], c, cook)
	}
	pc := PriceCheck{Restaurant: r, Lines: lines}
	switch {
	case when.Pickup:
		open, err := s.openAt(ctx, restaurantID, cook)
		if err != nil {
			return PriceCheck{}, err
		}
		pc.Serviceability = &Serviceability{OpenState: open, Zone: ZoneInfo{Status: ZoneOK}, SameZone: true}
	case to != nil:
		sv, err := s.serviceability(ctx, restaurantID, to.Lat, to.Lng, cook)
		if err != nil {
			return PriceCheck{}, err
		}
		pc.Serviceability = &sv
	}
	if when.At != nil && when.At.Sub(now) > conditionsHold {
		// Today's rain or rush says nothing about tomorrow's dinner.
		pc.Restaurant.BusyMinutes = 0
		if sv := pc.Serviceability; sv != nil && sv.Zone.Status != ZoneOutside {
			sv.Zone.Status, sv.Zone.Reason = ZoneOK, ""
			sv.Zone.DelayMinutes, sv.Zone.DelayReason, sv.Zone.ExtraFeePaise = 0, "", 0
		}
	}
	return pc, nil
}

// AdminList is every restaurant by name for the admin panel; q matches name or area.
func (s *Service) AdminList(ctx context.Context, q string, p httpx.Page) ([]catalogdb.GetRestaurantRow, bool, error) {
	arg := catalogdb.AdminListRestaurantsParams{MaxResults: int32(p.Limit + 1), Skip: int32(p.Offset)}
	if q = strings.TrimSpace(q); q != "" {
		arg.Q = pgtype.Text{String: q, Valid: true}
	}
	rows, err := s.q.AdminListRestaurants(ctx, arg)
	if err != nil {
		return nil, false, err
	}
	rows, more := httpx.Trim(rows, p)
	out := make([]catalogdb.GetRestaurantRow, len(rows))
	for i, r := range rows {
		out[i] = catalogdb.GetRestaurantRow(r)
	}
	return out, more, nil
}
