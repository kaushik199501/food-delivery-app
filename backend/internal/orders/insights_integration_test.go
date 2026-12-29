package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Business insights (#47) against real Postgres.
func TestInsights(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.svc.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	first := f.delivered(t, ctx)
	f.delivered(t, ctx)
	seed := f.delivered(t, ctx)
	now := time.Now()
	// One order 40 days ago: before a 30-day period.
	exec(`UPDATE orders.orders SET placed_at = $2 WHERE id = $1`, first.ID, now.AddDate(0, 0, -40))

	get := func(c *auth.Claims, days int) *Insights {
		t.Helper()
		in, err := f.svc.InsightsFor(ctx, c, f.restaurant, days, now)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in := get(f.owner, 30)
	if in.Customers.Total != 1 || in.Customers.New != 0 || in.Customers.Returning != 1 || in.Customers.OrderedAgain != 1 || in.Customers.Orders != 2 {
		t.Fatalf("customers %+v", in.Customers)
	}
	if len(in.Buyers) != 1 || in.Buyers[0].People != 1 { // two orders, one person that day
		t.Fatalf("buyers %+v", in.Buyers)
	}
	k := seed.PlacedAt.In(kolkata)
	if len(in.Week) != 7 || len(in.Week[0]) != 24 || in.Week[(int(k.Weekday())+6)%7][k.Hour()] != 2 {
		t.Fatalf("week %v", in.Week)
	}
	if len(in.Dishes) == 0 || in.Dishes[0].Quantity < 2 || in.Dishes[0].Orders != 2 {
		t.Fatalf("dishes %+v", in.Dishes)
	}
	if in = get(f.owner, 60); in.Customers.New != 1 || in.Customers.Orders != 3 {
		t.Fatalf("60 days: %+v", in.Customers)
	}
	if in.Benchmark != nil {
		t.Fatalf("compared with too few orders: %+v", in.Benchmark)
	}

	// Copies of one order make busy outlets nearby.
	copies := func(restaurant uuid.UUID, n int, paise int64) {
		exec(`INSERT INTO orders.orders SELECT (jsonb_populate_record(o, jsonb_build_object('id', gen_random_uuid(), 'code', substr(md5(random()::text), 1, 8),
			'restaurant_id', $2::uuid, 'idempotency_key', gen_random_uuid(), 'items_total_paise', $4::bigint, 'restaurant_discount_paise', 0, 'track_token', NULL))).*
			FROM orders.orders o, generate_series(1, $3::int) WHERE o.id = $1`, seed.ID, restaurant, n, paise)
	}
	copies(f.restaurant, 12, 40000)
	cat := f.svc.catalog.(*fakeCatalog)
	mine := uuid.New()
	boss := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRestaurantOwner, Scope: &f.restaurant}, {Name: auth.RoleRestaurantOwner, Scope: &mine}}}
	boss.Subject = uuid.NewString()
	copies(mine, 50, 90000)
	cat.peers = []Peer{{ID: mine, Alike: true, DistanceM: 100}}
	for i := range 4 {
		id := uuid.New()
		copies(id, 20+i, 30000)
		cat.peers = append(cat.peers, Peer{ID: id, Alike: true, DistanceM: 1000, Rating: 4, RatingCount: 5})
	}
	quiet := uuid.New()
	copies(quiet, 9, 30000)
	cat.peers = append(cat.peers, Peer{ID: quiet, Alike: true, DistanceM: 1000})
	// Four busy strangers, one quiet one and the owner's own outlet: too few.
	if b := get(boss, 30).Benchmark; b != nil {
		t.Fatalf("compared with too few: %+v", b)
	}
	other := uuid.New()
	copies(other, 30, 30000)
	cat.peers = append(cat.peers, Peer{ID: other, DistanceM: 2000, Rating: 4, RatingCount: 5})
	boss.Subject = uuid.NewString() // skip the hour's cache
	b := get(boss, 30).Benchmark
	if b == nil || b.Outlets != 5 || b.Alike || b.Km != 5 {
		t.Fatalf("benchmark %+v", b)
	}
	by := map[string]BenchmarkMetric{}
	for _, r := range b.Rows {
		by[r.Key] = r
	}
	if by["orders_a_day"].Standing != "behind" || by["average_order"].Standing != "better" || by["average_order"].Typical != 30000 || by["rejected"].Standing != "same" {
		t.Fatalf("rows %+v", b.Rows)
	}
	if _, ok := by["rating"]; ok {
		t.Fatal("compared a rating the outlet doesn't have")
	}

	cook := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRestaurantStaff, Scope: &f.restaurant}}}
	_, err := f.svc.InsightsFor(ctx, cook, f.restaurant, 30, now)
	wantErr(t, err, "not_found")
	_, err = f.svc.InsightsFor(ctx, f.owner, f.restaurant, 3, now)
	wantErr(t, err, "invalid_request")
}
