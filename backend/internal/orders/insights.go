package orders

import (
	"context"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Business insights (#47): who orders and when, which dishes sell, and how
// the outlet compares with others nearby. Menu visits, the start of the
// funnel, are counted by the catalog service.

// Insights is the page for the last days.
type Insights struct {
	From string `json:"from"`
	To   string `json:"to"`
	// People who ordered, by day; days without orders are left out.
	Buyers []BuyersDay `json:"buyers"`
	// Delivered orders: Week[0] is Monday, [18] is 6 pm to 7 pm.
	Week      [][]int          `json:"week"`
	Dishes    []DishSales      `json:"dishes"` // best first
	Customers InsightCustomers `json:"customers"`
	Benchmark *Benchmark       `json:"benchmark"` // null when there isn't enough to compare
}

// BuyersDay is how many people ordered on a day.
type BuyersDay struct {
	Day    string `json:"day"`
	People int    `json:"people"`
}

// DishSales is what one dish sold.
type DishSales struct {
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	Orders     int    `json:"orders"`
	SalesPaise int64  `json:"sales_paise"`
}

// InsightCustomers splits the people whose orders were delivered.
type InsightCustomers struct {
	Total        int   `json:"total"`
	New          int   `json:"new"`           // first delivered order here ever
	Returning    int   `json:"returning"`     // had one before this period
	OrderedAgain int   `json:"ordered_again"` // more than one in this period
	Orders       int   `json:"orders"`
	SalesPaise   int64 `json:"sales_paise"`
}

// Benchmark compares the outlet with the middle one of a group nearby. It
// never says who they are, or shows a group small enough to guess from.
type Benchmark struct {
	Outlets int               `json:"outlets"`
	Km      int               `json:"km"`
	Alike   bool              `json:"alike"` // same kind of food and price; otherwise any restaurant nearby
	Rows    []BenchmarkMetric `json:"rows"`
}

// BenchmarkMetric is one figure: this outlet's, the group's middle one, and
// whether this outlet is better, about the same or behind.
type BenchmarkMetric struct {
	Key      string  `json:"key"`
	Yours    float64 `json:"yours"`
	Typical  float64 `json:"typical"`
	Standing string  `json:"standing"`
}

const (
	benchmarkMinOutlets = 5  // fewer could be guessed
	benchmarkMinOrders  = 10 // delivered in the period, to count as an outlet
	benchmarkTTL        = time.Hour
)

// InsightsFor builds the page for the last days (7-90). Owners and managers only.
func (s *Service) InsightsFor(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, days int, now time.Time) (*Insights, error) {
	if !c.Manages(restaurantID) {
		return nil, errNotFound
	}
	if days < 7 || days > 90 {
		return nil, invalid("days must be 7 to 90")
	}
	from, to := salesRange(days, now)
	p := ordersdb.InsightBuyersParams{RestaurantID: restaurantID, FromAt: from, ToAt: to}
	buyers, err := s.q.InsightBuyers(ctx, p)
	if err != nil {
		return nil, err
	}
	hours, err := s.q.InsightHours(ctx, ordersdb.InsightHoursParams(p))
	if err != nil {
		return nil, err
	}
	dishes, err := s.q.InsightDishes(ctx, ordersdb.InsightDishesParams(p))
	if err != nil {
		return nil, err
	}
	cust, err := s.q.InsightCustomers(ctx, ordersdb.InsightCustomersParams{RestaurantID: restaurantID, FromAt: from, ToAt: to})
	if err != nil {
		return nil, err
	}
	out := &Insights{
		From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly),
		Buyers: make([]BuyersDay, 0, len(buyers)), Week: make([][]int, 7), Dishes: make([]DishSales, 0, len(dishes)),
		Customers: InsightCustomers{
			Total: int(cust.Total), New: int(cust.NewHere), Returning: int(cust.Total - cust.NewHere), OrderedAgain: int(cust.OrderedAgain),
			Orders: int(cust.Orders), SalesPaise: cust.SalesPaise,
		},
	}
	for _, b := range buyers {
		out.Buyers = append(out.Buyers, BuyersDay{Day: b.Day.Time.Format(time.DateOnly), People: int(b.People)})
	}
	for i := range out.Week {
		out.Week[i] = make([]int, 24)
	}
	for _, h := range hours {
		out.Week[h.Weekday-1][h.Hour] = int(h.Orders)
	}
	for _, d := range dishes {
		out.Dishes = append(out.Dishes, DishSales{Name: d.Name, Quantity: int(d.Quantity), Orders: int(d.Orders), SalesPaise: d.SalesPaise})
	}
	// The page is still useful without the comparison.
	if out.Benchmark, err = s.benchmark(ctx, c, restaurantID, days, from, to, now); err != nil {
		s.log.Warn("orders: benchmark", "restaurant", restaurantID, "err", err)
	}
	return out, nil
}

type benchmarkKey struct {
	restaurant uuid.UUID
	days       int
	viewer     string // each owner's own outlets are left out
}

type benchmarkCache struct {
	mu  sync.Mutex
	got map[benchmarkKey]benchmarkEntry
}

type benchmarkEntry struct {
	b  *Benchmark
	at time.Time
}

func (s *Service) benchmark(ctx context.Context, c *auth.Claims, id uuid.UUID, days int, from, to, now time.Time) (*Benchmark, error) {
	key := benchmarkKey{id, days, c.Subject}
	s.benchmarks.mu.Lock()
	e, ok := s.benchmarks.got[key]
	s.benchmarks.mu.Unlock()
	if ok && now.Sub(e.at) < benchmarkTTL {
		return e.b, nil
	}
	peers, err := s.catalog.Peers(ctx, id)
	if err != nil {
		return nil, err
	}
	// An owner knows the figures of their other outlets, so those can't be
	// part of the group.
	own := c.Outlets(auth.RoleRestaurantOwner, auth.RoleRestaurantManager)
	peers = slices.DeleteFunc(peers, func(p Peer) bool { return slices.Contains(own, p.ID) })
	ids := []uuid.UUID{id}
	for _, p := range peers {
		ids = append(ids, p.ID)
	}
	rows, err := s.q.InsightOutlets(ctx, ordersdb.InsightOutletsParams{RestaurantIds: ids, FromAt: from, ToAt: to, MinOrders: benchmarkMinOrders})
	if err != nil {
		return nil, err
	}
	rating, err := s.q.RestaurantRatingSummary(ctx, id)
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID]ordersdb.InsightOutletsRow{}
	for _, r := range rows {
		by[r.RestaurantID] = r
	}
	b := compare(by, id, peers, Peer{ID: id, Rating: rating.Rating, RatingCount: int(rating.RatingCount)}, days)

	s.benchmarks.mu.Lock()
	defer s.benchmarks.mu.Unlock()
	if s.benchmarks.got == nil {
		s.benchmarks.got = map[benchmarkKey]benchmarkEntry{}
	}
	for k, e := range s.benchmarks.got {
		if now.Sub(e.at) >= benchmarkTTL {
			delete(s.benchmarks.got, k)
		}
	}
	s.benchmarks.got[key] = benchmarkEntry{b, now}
	return b, nil
}

// compare picks the closest group with enough busy outlets and sets this
// outlet beside its middle one. nil: nothing fair to compare with.
func compare(by map[uuid.UUID]ordersdb.InsightOutletsRow, id uuid.UUID, peers []Peer, me Peer, days int) *Benchmark {
	mine, ok := by[id]
	if !ok {
		return nil
	}
	groups := []Benchmark{{Km: 5, Alike: true}, {Km: 10, Alike: true}, {Km: 5}, {Km: 10}}
	for _, g := range groups {
		var in []Peer
		for _, p := range peers {
			if _, busy := by[p.ID]; busy && p.DistanceM <= float64(g.Km)*1000 && (p.Alike || !g.Alike) {
				in = append(in, p)
			}
		}
		if len(in) < benchmarkMinOutlets {
			continue
		}
		g.Outlets = len(in)
		// round hides exact figures; up means more is better.
		add := func(key string, up bool, round float64, value func(ordersdb.InsightOutletsRow, Peer) (float64, bool)) {
			yours, ok := value(mine, me)
			if !ok {
				return
			}
			var vs []float64
			for _, p := range in {
				if v, ok := value(by[p.ID], p); ok {
					vs = append(vs, v)
				}
			}
			if len(vs) < benchmarkMinOutlets {
				return
			}
			g.Rows = append(g.Rows, BenchmarkMetric{Key: key, Yours: math.Round(yours/round) * round, Typical: math.Round(median(vs)/round) * round, Standing: standing(yours, median(vs), up)})
		}
		add("orders_a_day", true, 0.1, func(r ordersdb.InsightOutletsRow, _ Peer) (float64, bool) {
			return float64(r.Delivered) / float64(days), true
		})
		add("average_order", true, 1000, func(r ordersdb.InsightOutletsRow, _ Peer) (float64, bool) {
			return float64(r.SalesPaise) / float64(r.Delivered), true
		})
		add("orders_a_customer", true, 0.1, func(r ordersdb.InsightOutletsRow, _ Peer) (float64, bool) {
			return float64(r.Delivered) / float64(max(r.Customers, 1)), true
		})
		add("prep_minutes", false, 1, func(r ordersdb.InsightOutletsRow, _ Peer) (float64, bool) {
			return r.PrepMinutes, r.PrepMinutes > 0
		})
		add("rejected", false, 0.01, func(r ordersdb.InsightOutletsRow, _ Peer) (float64, bool) {
			return float64(r.Rejected) / float64(r.Rejected+r.Delivered), true
		})
		add("rating", true, 0.1, func(_ ordersdb.InsightOutletsRow, p Peer) (float64, bool) { return p.Rating, p.RatingCount > 0 })
		return &g
	}
	return nil
}

func median(vs []float64) float64 {
	slices.Sort(vs)
	n := len(vs)
	if n%2 == 1 {
		return vs[n/2]
	}
	return (vs[n/2-1] + vs[n/2]) / 2
}

// standing calls a difference under 5% the same.
func standing(yours, typical float64, up bool) string {
	switch d := yours - typical; {
	case math.Abs(d) <= 0.05*math.Abs(typical)+1e-9:
		return "same"
	case (d > 0) == up:
		return "better"
	}
	return "behind"
}
