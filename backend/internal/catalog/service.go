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
	DeleteZone(ctx context.Context, id uuid.UUID) (int64, error)
	ListHours(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogRestaurantHour, error)
	ReplaceHours(ctx context.Context, arg catalogdb.ReplaceHoursParams) error
	ValidShape(ctx context.Context, geojson string) (bool, error)
}

// Service holds catalog business logic.
type Service struct {
	q       Querier
	cache   cache.Cache
	menuTTL time.Duration
	log     *slog.Logger
	zoning  zoning
	now     func() time.Time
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
}

// Nearby lists restaurants around a point, nearest first, with open/closed and
// delivery time. With zones set up, only restaurants in the customer's zone are
// listed. Three queries whatever the list length. Not cached: results depend
// on the customer's exact location and the time.
func (s *Service) Nearby(ctx context.Context, p NearbyParams) (NearbyResult, error) {
	zone, err := s.ZoneAt(ctx, p.Lat, p.Lng)
	if err != nil {
		return NearbyResult{}, err
	}
	out := NearbyResult{Restaurants: []NearbyRestaurant{}, Zone: zone}
	if zone.Status == ZoneOutside {
		return out, nil
	}
	q := pgtype.Text{}
	if p.Query != "" {
		q = pgtype.Text{String: p.Query, Valid: true}
	}
	arg := catalogdb.ListNearbyRestaurantsParams{Lat: p.Lat, Lng: p.Lng, RadiusM: p.RadiusM, Query: q, MaxResults: p.Limit}
	if zone.ID != nil {
		arg.ZoneID = pgtype.UUID{Bytes: *zone.ID, Valid: true}
	}
	rows, err := s.q.ListNearbyRestaurants(ctx, arg)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	hours, err := s.q.ListHours(ctx, ids)
	if err != nil {
		return out, err
	}
	slots, now := slotsFromRows(hours), s.now()
	for _, r := range rows {
		out.Restaurants = append(out.Restaurants, NearbyRestaurant{
			ListNearbyRestaurantsRow: r,
			OpenState:                OpenAt(slots[r.ID], now),
			EtaMinutes:               geo.ETAMinutes(int(r.PrepTimeMinutes), int(r.DistanceM)),
		})
	}
	return out, nil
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
}

// MenuCategory groups items for display.
type MenuCategory struct {
	ID    uuid.UUID  `json:"id"`
	Name  string     `json:"name"`
	Items []MenuItem `json:"items"`
}

// RestaurantPage is everything the restaurant screen needs in one response.
type RestaurantPage struct {
	Restaurant catalogdb.GetRestaurantRow `json:"restaurant"`
	Menu       []MenuCategory             `json:"menu"`
	Hours      []Slot                     `json:"hours"`
	// Worked out per request from Hours (the rest of the page is cached).
	Open OpenState `json:"open"`
}

func pageKey(id uuid.UUID) string { return "catalog:restaurant-page:v2:" + id.String() }

// RestaurantPage returns a restaurant with its full menu. Menus change rarely,
// so the page is cached; it is built with exactly four queries however many
// categories the menu has.
func (s *Service) RestaurantPage(ctx context.Context, id uuid.UUID) (RestaurantPage, error) {
	var page RestaurantPage
	key := pageKey(id)
	if err := cache.GetJSON(ctx, s.cache, key, &page); err == nil {
		page.Open = OpenAt(page.Hours, s.now())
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
	page = RestaurantPage{Restaurant: r, Menu: groupMenu(cats, items), Hours: slotsFromRows(hours)[id]}
	if page.Hours == nil {
		page.Hours = []Slot{}
	}

	if err := cache.SetJSON(ctx, s.cache, key, page, s.menuTTL); err != nil {
		s.log.Warn("catalog: cache write failed", "err", err)
	}
	page.Open = OpenAt(page.Hours, s.now())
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
	return s.cache.Delete(ctx, pageKey(id))
}

// groupMenu attaches items to their categories in memory, keeping category order.
// Empty categories are left out.
func groupMenu(cats []catalogdb.ListMenuCategoriesRow, items []catalogdb.ListMenuItemsRow) []MenuCategory {
	byCat := make(map[uuid.UUID][]MenuItem, len(cats))
	for _, it := range items {
		byCat[it.CategoryID] = append(byCat[it.CategoryID], MenuItem{
			ID: it.ID, Name: it.Name, Description: it.Description, PricePaise: it.PricePaise,
			IsVeg: it.IsVeg, IsAvailable: it.IsAvailable, ImageURL: it.ImageUrl,
		})
	}
	out := make([]MenuCategory, 0, len(cats))
	for _, c := range cats {
		if its := byCat[c.ID]; len(its) > 0 {
			out = append(out, MenuCategory{ID: c.ID, Name: c.Name, Items: its})
		}
	}
	return out
}

// PriceCheck is what the order service needs to price a cart.
type PriceCheck struct {
	Restaurant catalogdb.GetRestaurantRow        `json:"restaurant"`
	Items      []catalogdb.ListMenuItemsByIDsRow `json:"items"`
	// Set when the caller sent the delivery point.
	Serviceability *Serviceability `json:"serviceability,omitempty"`
}

// LookupItems returns the restaurant and the requested items that belong to it.
// Items from other restaurants are simply missing from the result.
func (s *Service) LookupItems(ctx context.Context, restaurantID uuid.UUID, ids []uuid.UUID, to *geo.Point) (PriceCheck, error) {
	r, err := s.q.GetRestaurant(ctx, restaurantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PriceCheck{}, ErrNotFound
	}
	if err != nil {
		return PriceCheck{}, err
	}
	items, err := s.q.ListMenuItemsByIDs(ctx, catalogdb.ListMenuItemsByIDsParams{RestaurantID: restaurantID, Ids: ids})
	if err != nil {
		return PriceCheck{}, err
	}
	pc := PriceCheck{Restaurant: r, Items: items}
	if to != nil {
		sv, err := s.serviceability(ctx, restaurantID, to.Lat, to.Lng, s.now())
		if err != nil {
			return PriceCheck{}, err
		}
		pc.Serviceability = &sv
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
