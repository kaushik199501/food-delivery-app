package orders

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// SalesDay is one day on a restaurant's sales dashboard.
type SalesDay struct {
	Day        string `json:"day"` // YYYY-MM-DD, Kolkata
	Delivered  int    `json:"delivered"`
	Rejected   int    `json:"rejected"`
	Cancelled  int    `json:"cancelled"`
	SalesPaise int64  `json:"sales_paise"`
}

// TopDish is a best seller on the sales dashboard.
type TopDish struct {
	ItemID     uuid.UUID `json:"item_id"`
	Name       string    `json:"name"`
	Quantity   int       `json:"quantity"`
	SalesPaise int64     `json:"sales_paise"`
}

// Sales is a restaurant's dashboard for the last few days. Food sales are
// the dish prices after the restaurant's own discounts, before commission.
type Sales struct {
	From          string     `json:"from"`
	To            string     `json:"to"`
	Days          []SalesDay `json:"days"`
	Hours         []int      `json:"hours"` // delivered orders by hour of day, 0-23
	TopDishes     []TopDish  `json:"top_dishes"`
	Orders        int        `json:"orders"`
	SalesPaise    int64      `json:"sales_paise"`
	AvgOrderPaise int64      `json:"avg_order_paise"`
	Rejected      int        `json:"rejected"`
	Cancelled     int        `json:"cancelled"`
	Missed        int        `json:"missed"`
	// RejectionRate is rejected / (delivered + rejected), 0-1.
	RejectionRate float64 `json:"rejection_rate"`
	AcceptMinutes float64 `json:"accept_minutes"`
	PrepMinutes   float64 `json:"prep_minutes"`
	Rating        float64 `json:"rating"`
	RatingCount   int     `json:"rating_count"`
}

// SalesFor builds the dashboard for the last days (1-90) up to today, in
// Kolkata days. Owners and managers only.
func (s *Service) SalesFor(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID, days int, now time.Time) (*Sales, error) {
	if !c.Manages(restaurantID) && !c.Staff(auth.RoleStaffCatalog, auth.RoleStaffFinance) {
		return nil, errNotFound
	}
	if days < 1 || days > 90 {
		return nil, invalid("days must be 1 to 90")
	}
	from, to := salesRange(days, now)
	p := ordersdb.SalesByDayParams{RestaurantID: restaurantID, FromAt: from, ToAt: to}
	byDay, err := s.q.SalesByDay(ctx, p)
	if err != nil {
		return nil, err
	}
	byHour, err := s.q.SalesByHour(ctx, ordersdb.SalesByHourParams(p))
	if err != nil {
		return nil, err
	}
	top, err := s.q.SalesTopDishes(ctx, ordersdb.SalesTopDishesParams(p))
	if err != nil {
		return nil, err
	}
	times, err := s.q.SalesTimes(ctx, ordersdb.SalesTimesParams(p))
	if err != nil {
		return nil, err
	}
	rating, err := s.q.RestaurantRatingSummary(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	out := &Sales{
		From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly),
		Hours: make([]int, 24), TopDishes: make([]TopDish, 0, len(top)),
		Missed: int(times.Missed), AcceptMinutes: round1(times.AcceptMinutes), PrepMinutes: round1(times.PrepMinutes),
		Rating: rating.Rating, RatingCount: int(rating.RatingCount),
	}
	// Every day in the range, so a chart has no gaps.
	got := map[string]ordersdb.SalesByDayRow{}
	for _, d := range byDay {
		got[d.Day.Time.Format(time.DateOnly)] = d
	}
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		r := got[key]
		out.Days = append(out.Days, SalesDay{Day: key, Delivered: int(r.Delivered), Rejected: int(r.Rejected), Cancelled: int(r.Cancelled), SalesPaise: r.SalesPaise})
		out.Orders += int(r.Delivered)
		out.Rejected += int(r.Rejected)
		out.Cancelled += int(r.Cancelled)
		out.SalesPaise += r.SalesPaise
	}
	for _, h := range byHour {
		if h.Hour >= 0 && h.Hour < 24 {
			out.Hours[h.Hour] = int(h.Orders)
		}
	}
	for _, t := range top {
		out.TopDishes = append(out.TopDishes, TopDish{ItemID: t.ItemID, Name: t.Name, Quantity: int(t.Quantity), SalesPaise: t.SalesPaise})
	}
	if out.Orders > 0 {
		out.AvgOrderPaise = out.SalesPaise / int64(out.Orders)
	}
	if n := out.Orders + out.Rejected; n > 0 {
		out.RejectionRate = float64(out.Rejected) / float64(n)
	}
	return out, nil
}

// OutletSales is one outlet's part of the combined page.
type OutletSales struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Orders       int       `json:"orders"`
	SalesPaise   int64     `json:"sales_paise"`
	Rejected     int       `json:"rejected"`
	Cancelled    int       `json:"cancelled"`
	Missed       int       `json:"missed"`
}

// CombinedSales adds up every outlet somebody owns or manages (#44).
type CombinedSales struct {
	From          string        `json:"from"`
	To            string        `json:"to"`
	Days          []SalesDay    `json:"days"`
	Outlets       []OutletSales `json:"outlets"` // best seller first
	Orders        int           `json:"orders"`
	SalesPaise    int64         `json:"sales_paise"`
	AvgOrderPaise int64         `json:"avg_order_paise"`
}

// SalesAcross is SalesFor over all the caller's outlets, in one query.
func (s *Service) SalesAcross(ctx context.Context, c *auth.Claims, days int, now time.Time) (*CombinedSales, error) {
	if days < 1 || days > 90 {
		return nil, invalid("days must be 1 to 90")
	}
	ids := c.Outlets(auth.RoleRestaurantOwner, auth.RoleRestaurantManager)
	if len(ids) == 0 {
		return nil, errForbidden
	}
	from, to := salesRange(days, now)
	rows, err := s.q.SalesByOutlet(ctx, ordersdb.SalesByOutletParams{RestaurantIds: ids, FromAt: from, ToAt: to})
	if err != nil {
		return nil, err
	}
	out := &CombinedSales{From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly)}
	at := map[string]int{}
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		at[d.Format(time.DateOnly)] = len(out.Days)
		out.Days = append(out.Days, SalesDay{Day: d.Format(time.DateOnly)})
	}
	by := map[uuid.UUID]*OutletSales{}
	for _, id := range ids {
		by[id] = &OutletSales{RestaurantID: id}
	}
	for _, r := range rows {
		o, d := by[r.RestaurantID], &out.Days[at[r.Day.Time.Format(time.DateOnly)]]
		o.Orders += int(r.Delivered)
		o.SalesPaise += r.SalesPaise
		o.Rejected += int(r.Rejected)
		o.Cancelled += int(r.Cancelled)
		o.Missed += int(r.Missed)
		d.Delivered += int(r.Delivered)
		d.Rejected += int(r.Rejected)
		d.Cancelled += int(r.Cancelled)
		d.SalesPaise += r.SalesPaise
		out.Orders += int(r.Delivered)
		out.SalesPaise += r.SalesPaise
	}
	for _, id := range ids {
		out.Outlets = append(out.Outlets, *by[id])
	}
	slices.SortStableFunc(out.Outlets, func(a, b OutletSales) int { return cmp.Compare(b.SalesPaise, a.SalesPaise) })
	if out.Orders > 0 {
		out.AvgOrderPaise = out.SalesPaise / int64(out.Orders)
	}
	return out, nil
}

// salesRange is the last days up to the end of today, in Kolkata.
func salesRange(days int, now time.Time) (from, to time.Time) {
	k := now.In(kolkata)
	to = time.Date(k.Year(), k.Month(), k.Day(), 0, 0, 0, 0, kolkata).AddDate(0, 0, 1)
	return to.AddDate(0, 0, -days), to
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
