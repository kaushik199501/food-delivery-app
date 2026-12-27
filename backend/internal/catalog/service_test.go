package catalog

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
)

// fakeQuerier counts calls so tests can assert query counts (no N+1).
type fakeQuerier struct {
	restaurants map[uuid.UUID]catalogdb.GetRestaurantRow
	cats        []catalogdb.ListMenuCategoriesRow
	items       []catalogdb.ListMenuItemsRow
	calls       int
	lastNearby  catalogdb.ListNearbyRestaurantsParams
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
	if len(page.Menu) != 2 || page.Menu[0].Name != "Starters" || page.Menu[1].Name != "Mains" {
		t.Fatalf("unexpected menu grouping: %+v", page.Menu)
	}
	if got := len(page.Menu[1].Items); got != 2 {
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

func newTestServer(q Querier) http.Handler {
	svc := NewService(q, cache.NewMemory(), time.Minute, discardLog())
	r := chi.NewRouter()
	NewHandler(svc, discardLog()).Routes(r)
	return r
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
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.url, nil))
		if rec.Code != c.want {
			t.Errorf("%s: want %d, got %d (%s)", c.url, c.want, rec.Code, rec.Body)
		}
	}
	if p := q.lastNearby; p.RadiusM != 3000 || p.MaxResults != 10 || p.Query.String != "biryani" {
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
	if body.Restaurant.Name != "Test Kitchen" || len(body.Menu) != 2 {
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
