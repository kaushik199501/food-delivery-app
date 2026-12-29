package orders

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
)

// Analytics for staff (#54): how the business does by day and zone, and
// whether customers come back. Counts only, never who.

const (
	analyticsMaxDays = 366
	reasonUnpaid     = "payment not completed in time" // a checkout nobody paid for
	cohortTTL        = 10 * time.Minute                // reads every delivered order, and changes slowly
)

// AnalyticsDay is one Kolkata day in one zone. Sums, not averages, so the
// page can add up any mix of days and zones.
type AnalyticsDay struct {
	Day             string     `json:"day"`
	ZoneID          *uuid.UUID `json:"zone_id,omitempty"` // none: placed before zones were kept
	Orders          int        `json:"orders"`
	Delivered       int        `json:"delivered"`
	Rejected        int        `json:"rejected"`
	Cancelled       int        `json:"cancelled"`
	SalesPaise      int64      `json:"sales_paise"`
	Timed           int        `json:"timed"` // brought by our riders
	DeliverySeconds int64      `json:"delivery_seconds"`
	Late            int        `json:"late"`
}

// AnalyticsReason is why orders in a zone were not delivered.
type AnalyticsReason struct {
	ZoneID *uuid.UUID `json:"zone_id,omitempty"`
	Status string     `json:"status"`
	Reason string     `json:"reason"`
	Orders int        `json:"orders"`
}

// Analytics covers from up to and including to.
type Analytics struct {
	From    string            `json:"from"`
	To      string            `json:"to"`
	Rows    []AnalyticsDay    `json:"rows"`
	Reasons []AnalyticsReason `json:"reasons"`
}

// Cohort is the customers whose first delivered order was in one week or
// month. Active[0] is all of them; Active[n] ordered again n periods later.
type Cohort struct {
	Start  string `json:"start"`
	Active []int  `json:"active"`
}

type cohortKey struct {
	unit string
	zone uuid.UUID
}

type cohortEntry struct {
	cohorts []Cohort
	at      time.Time
}

type cohortCache struct {
	mu  sync.Mutex
	got map[cohortKey]cohortEntry
}

// Analytics adds up the orders placed from one Kolkata day to another, both included.
func (s *Service) Analytics(ctx context.Context, from, to string) (*Analytics, error) {
	a, err := time.ParseInLocation(time.DateOnly, from, kolkata)
	if err != nil {
		return nil, invalid("from must be a date like 2026-12-31")
	}
	b, err := time.ParseInLocation(time.DateOnly, to, kolkata)
	if err != nil {
		return nil, invalid("to must be a date like 2026-12-31")
	}
	end := b.AddDate(0, 0, 1)
	if !a.Before(end) || end.After(a.AddDate(0, 0, analyticsMaxDays)) {
		return nil, invalid("choose 1 to 366 days")
	}
	days, err := s.q.AnalyticsDays(ctx, ordersdb.AnalyticsDaysParams{FromAt: a, ToAt: end, Unpaid: reasonUnpaid})
	if err != nil {
		return nil, err
	}
	reasons, err := s.q.AnalyticsReasons(ctx, ordersdb.AnalyticsReasonsParams{FromAt: a, ToAt: end, Unpaid: reasonUnpaid})
	if err != nil {
		return nil, err
	}
	out := &Analytics{From: from, To: to, Rows: make([]AnalyticsDay, 0, len(days)), Reasons: make([]AnalyticsReason, 0, len(reasons))}
	for _, d := range days {
		out.Rows = append(out.Rows, AnalyticsDay{Day: d.Day.Time.Format(time.DateOnly), ZoneID: idPtr(d.ZoneID), Orders: int(d.Orders), Delivered: int(d.Delivered),
			Rejected: int(d.Rejected), Cancelled: int(d.Cancelled), SalesPaise: d.SalesPaise, Timed: int(d.Timed), DeliverySeconds: d.DeliverySeconds, Late: int(d.Late)})
	}
	for _, r := range reasons {
		out.Reasons = append(out.Reasons, AnalyticsReason{ZoneID: idPtr(r.ZoneID), Status: r.Status, Reason: r.CancelReason, Orders: int(r.Orders)})
	}
	return out, nil
}

// periods lists the starts of the last n weeks (from Monday) or months, the current one last.
func periods(unit string, n int, now time.Time) []time.Time {
	k := now.In(kolkata)
	start := time.Date(k.Year(), k.Month(), 1, 0, 0, 0, 0, kolkata)
	if unit == "week" {
		start = time.Date(k.Year(), k.Month(), k.Day()-(int(k.Weekday())+6)%7, 0, 0, 0, 0, kolkata)
	}
	out := make([]time.Time, n)
	for i := range out {
		back := i - n + 1
		if unit == "week" {
			out[i] = start.AddDate(0, 0, 7*back)
		} else {
			out[i] = start.AddDate(0, back, 0)
		}
	}
	return out
}

// Cohorts shows how many new customers of each of the last 8 weeks or 6
// months came back, up to the running one.
func (s *Service) Cohorts(ctx context.Context, unit string, zone *uuid.UUID, now time.Time) ([]Cohort, error) {
	n := map[string]int{"week": 8, "month": 6}[unit]
	if n == 0 {
		return nil, invalid("by must be week or month")
	}
	key := cohortKey{unit: unit}
	if zone != nil {
		key.zone = *zone
	}
	s.cohorts.mu.Lock()
	e, ok := s.cohorts.got[key]
	s.cohorts.mu.Unlock()
	if ok && now.Sub(e.at) < cohortTTL {
		return e.cohorts, nil
	}
	starts := periods(unit, n, now)
	rows, err := s.q.AnalyticsCohorts(ctx, ordersdb.AnalyticsCohortsParams{Unit: unit, FromAt: starts[0], ZoneID: nullID(zone)})
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	out := make([]Cohort, n)
	for i, d := range starts {
		at[d.Format(time.DateOnly)] = i
		out[i] = Cohort{Start: d.Format(time.DateOnly), Active: make([]int, n-i)}
	}
	for _, r := range rows {
		c, okC := at[r.Start.Time.Format(time.DateOnly)]
		p, okP := at[r.Period.Time.Format(time.DateOnly)]
		if okC && okP && p >= c {
			out[c].Active[p-c] = int(r.Customers)
		}
	}
	s.cohorts.mu.Lock()
	if s.cohorts.got == nil || len(s.cohorts.got) > 200 {
		s.cohorts.got = map[cohortKey]cohortEntry{}
	}
	s.cohorts.got[key] = cohortEntry{out, now}
	s.cohorts.mu.Unlock()
	return out, nil
}

func (h *Handler) analyticsRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/analytics", h.analytics)
		r.Get("/v1/admin/analytics/cohorts", h.analyticsCohorts)
	})
}

func (h *Handler) analytics(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Analytics(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) analyticsCohorts(w http.ResponseWriter, r *http.Request) {
	var zone *uuid.UUID
	if v := r.URL.Query().Get("zone_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			h.fail(w, invalid("zone_id must be a zone"))
			return
		}
		zone = &id
	}
	out, err := h.svc.Cohorts(r.Context(), r.URL.Query().Get("by"), zone, time.Now())
	h.reply(w, http.StatusOK, map[string][]Cohort{"cohorts": out}, err)
}

func idPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}
