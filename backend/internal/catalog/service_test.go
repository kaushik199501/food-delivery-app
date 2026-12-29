package catalog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
)

// fakeQuerier counts calls so tests can assert query counts (no N+1).
type fakeQuerier struct {
	noZones
	noMenuExtras
	noDiscovery
	restaurants map[uuid.UUID]catalogdb.GetRestaurantRow
	cats        []catalogdb.ListMenuCategoriesRow
	items       []catalogdb.ListMenuItemsRow
	calls       int
	lastNearby  catalogdb.ListNearbyRestaurantsParams
}

func (f *fakeQuerier) SetRestaurantAccepting(_ context.Context, p catalogdb.SetRestaurantAcceptingParams) (int64, error) {
	r, ok := f.restaurants[p.ID]
	if !ok {
		return 0, nil
	}
	r.IsAcceptingOrders = p.Accepting
	f.restaurants[p.ID] = r
	return 1, nil
}

func (f *fakeQuerier) AdminListRestaurants(context.Context, catalogdb.AdminListRestaurantsParams) ([]catalogdb.AdminListRestaurantsRow, error) {
	return nil, nil
}

func (f *fakeQuerier) SetMenuItemAvailable(_ context.Context, p catalogdb.SetMenuItemAvailableParams) (int64, error) {
	if _, ok := f.restaurants[p.RestaurantID]; !ok {
		return 0, nil
	}
	for i := range f.items {
		if f.items[i].ID == p.ID {
			f.items[i].IsAvailable = p.Available
			return 1, nil
		}
	}
	return 0, nil
}

func (f *fakeQuerier) ListNearbyRestaurants(_ context.Context, p catalogdb.ListNearbyRestaurantsParams) ([]catalogdb.ListNearbyRestaurantsRow, error) {
	f.calls++
	f.lastNearby = p
	return []catalogdb.ListNearbyRestaurantsRow{}, nil
}

func (f *fakeQuerier) GetRestaurant(_ context.Context, id uuid.UUID) (catalogdb.GetRestaurantRow, error) {
	f.calls++
	r, ok := f.restaurants[id]
	if !ok {
		return r, pgx.ErrNoRows
	}
	return r, nil
}

func (f *fakeQuerier) ListMenuCategories(context.Context, uuid.UUID) ([]catalogdb.ListMenuCategoriesRow, error) {
	f.calls++
	return f.cats, nil
}

func (f *fakeQuerier) ListMenuItemsByIDs(context.Context, catalogdb.ListMenuItemsByIDsParams) ([]catalogdb.ListMenuItemsByIDsRow, error) {
	f.calls++
	return nil, nil
}

func (f *fakeQuerier) ListMenuItems(context.Context, uuid.UUID) ([]catalogdb.ListMenuItemsRow, error) {
	f.calls++
	return f.items, nil
}

func newFixture() (*fakeQuerier, uuid.UUID) {
	rid := uuid.New()
	starters, mains, empty := uuid.New(), uuid.New(), uuid.New()
	return &fakeQuerier{
		restaurants: map[uuid.UUID]catalogdb.GetRestaurantRow{rid: {ID: rid, Name: "Test Kitchen"}},
		cats: []catalogdb.ListMenuCategoriesRow{
			{ID: starters, Name: "Starters", SortOrder: 0},
			{ID: empty, Name: "Empty", SortOrder: 1},
			{ID: mains, Name: "Mains", SortOrder: 2},
		},
		items: []catalogdb.ListMenuItemsRow{
			{ID: uuid.New(), CategoryID: mains, Name: "Kosha Mangsho", PricePaise: 38000},
			{ID: uuid.New(), CategoryID: starters, Name: "Fish Fry", PricePaise: 18000},
			{ID: uuid.New(), CategoryID: mains, Name: "Shukto", PricePaise: 16000, IsVeg: true},
		},
	}, rid
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestRestaurantPageGroupsMenuInThreeQueriesAndCaches(t *testing.T) {
	q, rid := newFixture()
	svc := NewService(q, cache.NewMemory(), time.Minute, discardLog())

	page, err := svc.RestaurantPage(context.Background(), rid)
	if err != nil {
		t.Fatal(err)
	}
	if q.calls != 3 {
		t.Fatalf("want 3 queries for the page, got %d", q.calls)
	}
	// Empty categories stay (the menu editor fills them); the customer app skips them.
	if len(page.Menu) != 3 || page.Menu[0].Name != "Starters" || page.Menu[1].Name != "Empty" || len(page.Menu[1].Items) != 0 || page.Menu[2].Name != "Mains" {
		t.Fatalf("unexpected menu grouping: %+v", page.Menu)
	}
	if !page.Menu[0].ServedNow || !page.Menu[0].Items[0].ServedNow {
		t.Fatal("dishes without serving times are served whenever the restaurant is open")
	}
	if got := len(page.Menu[2].Items); got != 2 {
		t.Fatalf("want 2 mains, got %d", got)
	}

	if _, err := svc.RestaurantPage(context.Background(), rid); err != nil {
		t.Fatal(err)
	}
	if q.calls != 3 {
		t.Fatalf("second load should be served from cache, got %d queries", q.calls)
	}

	if err := svc.InvalidateRestaurant(context.Background(), rid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestaurantPage(context.Background(), rid); err != nil {
		t.Fatal(err)
	}
	if q.calls != 6 {
		t.Fatalf("after invalidation the page should reload, got %d queries", q.calls)
	}
}

func TestRestaurantPageNotFound(t *testing.T) {
	q, _ := newFixture()
	svc := NewService(q, cache.NewMemory(), time.Minute, discardLog())
	if _, err := svc.RestaurantPage(context.Background(), uuid.New()); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

var testSigner, _ = auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))

func newTestServer(q Querier) http.Handler {
	svc := NewService(q, cache.NewMemory(), time.Minute, discardLog())
	r := chi.NewRouter()
	NewHandler(svc, testSigner.Verifier(), discardLog()).Routes(r)
	return r
}

func bearer(t *testing.T, roles ...auth.Role) string {
	t.Helper()
	tok, _, err := testSigner.Sign(auth.Claims{App: "restaurant", Roles: roles}, uuid.NewString(), auth.AudienceAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + tok
}

func TestManageAvailability(t *testing.T) {
	q, rid := newFixture()
	srv := newTestServer(q)
	other := uuid.New()
	item := q.items[0].ID
	put := func(path, body, authz string) int {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec.Code
	}
	page := func() RestaurantPage {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/restaurants/"+rid.String(), nil))
		var p RestaurantPage
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		return p
	}
	_ = page() // warm the cache

	itemPath := "/v1/restaurants/" + rid.String() + "/items/" + item.String() + "/availability"
	openPath := "/v1/restaurants/" + rid.String() + "/accepting-orders"
	staff := bearer(t, auth.Role{Name: auth.RoleRestaurantStaff, Scope: &rid})
	for _, c := range []struct {
		name, path, body, authz string
		want                    int
	}{
		{"no token", itemPath, `{"available":false}`, "", http.StatusUnauthorized},
		{"customer", itemPath, `{"available":false}`, bearer(t, auth.Role{Name: auth.RoleCustomer}), http.StatusForbidden},
		{"other restaurant's staff", itemPath, `{"available":false}`, bearer(t, auth.Role{Name: auth.RoleRestaurantStaff, Scope: &other}), http.StatusForbidden},
		{"missing field", itemPath, `{}`, staff, http.StatusBadRequest},
		{"unknown item", "/v1/restaurants/" + rid.String() + "/items/" + uuid.NewString() + "/availability", `{"available":false}`, staff, http.StatusNotFound},
		{"staff marks item out", itemPath, `{"available":false}`, staff, http.StatusOK},
		{"staff pauses orders", openPath, `{"accepting":false}`, staff, http.StatusOK},
	} {
		if got := put(c.path, c.body, c.authz); got != c.want {
			t.Errorf("%s: want %d, got %d", c.name, c.want, got)
		}
	}
	// The cached page was dropped, so customers see the change at once.
	p := page()
	if p.Restaurant.IsAcceptingOrders {
		t.Error("restaurant still shows open")
	}
	for _, c := range p.Menu {
		for _, it := range c.Items {
			if it.ID == item && it.IsAvailable {
				t.Error("item still shows available")
			}
		}
	}
}

func TestListNearbyValidation(t *testing.T) {
	q, _ := newFixture()
	srv := newTestServer(q)
	cases := []struct {
		url  string
		want int
	}{
		{"/v1/restaurants", http.StatusBadRequest},
		{"/v1/restaurants?lat=abc&lng=88.35", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=200", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=88.35&radius_m=50000", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=88.35&limit=0", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=88.35", http.StatusOK},
		{"/v1/restaurants?lat=22.55&lng=88.35&radius_m=3000&limit=10&q=biryani", http.StatusOK},
		{"/v1/restaurants?lat=22.55&lng=88.35&sort=rating&min_rating=4&veg=1&max_eta=30&max_cost_paise=40000&cuisine=Bengali", http.StatusOK},
		{"/v1/restaurants?lat=22.55&lng=88.35&collection=top_rated", http.StatusOK},
		{"/v1/restaurants?lat=22.55&lng=88.35&sort=random", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=88.35&min_rating=9", http.StatusBadRequest},
		{"/v1/restaurants?lat=22.55&lng=88.35&collection=nope", http.StatusBadRequest},
		{"/v1/search?lat=22.55&lng=88.35&q=b", http.StatusBadRequest},
		{"/v1/search?lat=22.55&lng=88.35&q=biryani", http.StatusOK},
		{"/v1/home?lat=22.55", http.StatusBadRequest},
		{"/v1/home?lat=22.55&lng=88.35", http.StatusOK},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.url, nil))
		if rec.Code != c.want {
			t.Errorf("%s: want %d, got %d (%s)", c.url, c.want, rec.Code, rec.Body)
		}
	}
	// The database returns every candidate; the limit applies after ranking.
	if p := q.lastNearby; p.MaxResults != maxCandidates {
		t.Errorf("candidates: %+v", p)
	}
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/restaurants?lat=22.55&lng=88.35&radius_m=3000&limit=10&q=biryani", nil))
	if p := q.lastNearby; p.RadiusM != 3000 || p.Query.String != "biryani" {
		t.Errorf("params not passed through: %+v", p)
	}
}

func TestRestaurantPageHTTP(t *testing.T) {
	q, rid := newFixture()
	srv := newTestServer(q)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/restaurants/"+rid.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	var body RestaurantPage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Restaurant.Name != "Test Kitchen" || len(body.Menu) != 3 {
		t.Fatalf("unexpected body: %+v", body)
	}

	for url, want := range map[string]int{
		"/v1/restaurants/not-a-uuid":          http.StatusBadRequest,
		"/v1/restaurants/" + uuid.NewString(): http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != want {
			t.Errorf("%s: want %d, got %d", url, want, rec.Code)
		}
	}
}

// noZones: no zones and no hours set, so everything is deliverable and open.
type noZones struct{}

func (noZones) CountZones(context.Context) (int64, error) { return 0, nil }
func (noZones) ZoneAt(context.Context, catalogdb.ZoneAtParams) (catalogdb.ZoneAtRow, error) {
	return catalogdb.ZoneAtRow{}, pgx.ErrNoRows
}
func (noZones) RestaurantInZone(context.Context, catalogdb.RestaurantInZoneParams) (bool, error) {
	return true, nil
}
func (noZones) ListZones(context.Context) ([]catalogdb.ListZonesRow, error) { return nil, nil }
func (noZones) CreateZone(context.Context, catalogdb.CreateZoneParams) (uuid.UUID, error) {
	return uuid.New(), nil
}
func (noZones) UpdateZone(context.Context, catalogdb.UpdateZoneParams) (int64, error) { return 1, nil }
func (noZones) PauseZone(context.Context, catalogdb.PauseZoneParams) (int64, error)   { return 1, nil }
func (noZones) DeleteZone(context.Context, uuid.UUID) (int64, error)                  { return 1, nil }
func (noZones) SetZoneIncident(context.Context, catalogdb.SetZoneIncidentParams) (int64, error) {
	return 0, nil
}

func (noZones) SetZoneDelay(context.Context, catalogdb.SetZoneDelayParams) (int64, error) {
	return 1, nil
}
func (noZones) SetRestaurantBusy(context.Context, catalogdb.SetRestaurantBusyParams) (int64, error) {
	return 1, nil
}
func (noZones) ListHours(context.Context, []uuid.UUID) ([]catalogdb.CatalogRestaurantHour, error) {
	return nil, nil
}
func (noZones) ReplaceHours(context.Context, catalogdb.ReplaceHoursParams) error { return nil }
func (noZones) ValidShape(context.Context, string) (bool, error)                 { return true, nil }

// noMenuExtras: no sizes or add-ons anywhere.
type noMenuExtras struct{}

func (noMenuExtras) ListVariantsForRestaurant(context.Context, uuid.UUID) ([]catalogdb.CatalogMenuVariant, error) {
	return nil, nil
}
func (noMenuExtras) ListAddonGroupsForRestaurant(context.Context, uuid.UUID) ([]catalogdb.CatalogAddonGroup, error) {
	return nil, nil
}
func (noMenuExtras) ListAddonsForRestaurant(context.Context, uuid.UUID) ([]catalogdb.CatalogAddon, error) {
	return nil, nil
}
func (noMenuExtras) ListVariantsByItems(context.Context, []uuid.UUID) ([]catalogdb.CatalogMenuVariant, error) {
	return nil, nil
}
func (noMenuExtras) ListAddonGroupsByItems(context.Context, []uuid.UUID) ([]catalogdb.CatalogAddonGroup, error) {
	return nil, nil
}
func (noMenuExtras) ListAddonsByItems(context.Context, []uuid.UUID) ([]catalogdb.CatalogAddon, error) {
	return nil, nil
}

// noDiscovery: no dish matches, no banners.
type noDiscovery struct{}

func (noDiscovery) RestaurantsWithDiet(context.Context, catalogdb.RestaurantsWithDietParams) ([]uuid.UUID, error) {
	return nil, nil
}

func (noDiscovery) SearchDishes(context.Context, catalogdb.SearchDishesParams) ([]catalogdb.SearchDishesRow, error) {
	return nil, nil
}
func (noDiscovery) ListLiveBanners(context.Context) ([]catalogdb.ListLiveBannersRow, error) {
	return nil, nil
}

func (noDiscovery) RestaurantBilling(context.Context, []uuid.UUID) ([]catalogdb.RestaurantBillingRow, error) {
	return nil, nil
}
