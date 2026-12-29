package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

// Payout is one weekly payout and the commission invoice that goes with it.
type Payout struct {
	ID                 uuid.UUID  `json:"id"`
	RestaurantID       uuid.UUID  `json:"restaurant_id"`
	RestaurantName     string     `json:"restaurant_name"`
	PeriodStart        string     `json:"period_start"`
	PeriodEnd          string     `json:"period_end"`
	Orders             int32      `json:"orders"`
	FoodPaise          int64      `json:"food_paise"`
	FoodGSTPaise       int64      `json:"food_gst_paise"`
	CommissionPaise    int64      `json:"commission_paise"`
	CommissionGSTPaise int64      `json:"commission_gst_paise"`
	AdsPaise           int64      `json:"ads_paise"` // sponsored listings (#46), before GST
	AdsGSTPaise        int64      `json:"ads_gst_paise"`
	AdjustmentsPaise   int64      `json:"adjustments_paise"`
	NetPaise           int64      `json:"net_paise"`
	TDSPaise           int64      `json:"tds_paise"`
	TCSPaise           int64      `json:"tcs_paise"`
	PayPaise           int64      `json:"pay_paise"`
	Status             string     `json:"status"`
	Reference          string     `json:"reference,omitempty"`
	Failure            string     `json:"failure,omitempty"`
	PaidAt             *time.Time `json:"paid_at,omitempty"`
	InvoiceNo          string     `json:"invoice_no"`
	InvoiceDate        string     `json:"invoice_date"`
	BankLast4          string     `json:"bank_account_last4,omitempty"`
	HasPAN             bool       `json:"has_pan"`
}

func dateStr(d pgtype.Date) string { return d.Time.Format(time.DateOnly) }

func toPayout(p ledgerdb.LedgerPayout) Payout {
	var b Billing
	_ = json.Unmarshal(p.Billing, &b)
	return Payout{
		ID: p.ID, RestaurantID: p.RestaurantID, RestaurantName: b.Name, PeriodStart: dateStr(p.PeriodStart), PeriodEnd: dateStr(p.PeriodEnd),
		Orders: p.Orders, FoodPaise: p.FoodPaise, FoodGSTPaise: p.FoodGstPaise, CommissionPaise: p.CommissionPaise,
		CommissionGSTPaise: p.CommissionGstPaise, AdsPaise: p.AdsPaise, AdsGSTPaise: p.AdsGstPaise, AdjustmentsPaise: p.AdjustmentsPaise, NetPaise: p.NetPaise,
		TDSPaise: p.TdsPaise, TCSPaise: p.TcsPaise, PayPaise: p.PayPaise, Status: p.Status, Reference: p.Reference,
		Failure: p.Failure, PaidAt: p.PaidAt, InvoiceNo: p.InvoiceNo, InvoiceDate: dateStr(p.InvoiceDate),
		BankLast4: b.BankLast4, HasPAN: b.HasPAN,
	}
}

// PayoutFilter narrows the admin list.
type PayoutFilter struct {
	Week         *time.Time
	Status       string
	RestaurantID *uuid.UUID
}

// ListPayouts lists payouts, newest week first (up to 500).
func (s *Service) ListPayouts(ctx context.Context, f PayoutFilter) ([]Payout, error) {
	p := ledgerdb.ListPayoutsParams{MaxRows: 500}
	if f.Week != nil {
		p.PeriodStart = pgDate(WeekStart(*f.Week))
	}
	if f.Status != "" {
		p.Status = pgtype.Text{String: f.Status, Valid: true}
	}
	if f.RestaurantID != nil {
		p.RestaurantID = uuid.NullUUID{UUID: *f.RestaurantID, Valid: true}
	}
	rows, err := s.q.ListPayouts(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Payout, len(rows))
	for i, r := range rows {
		out[i] = toPayout(r)
	}
	return out, nil
}

// GetPayout returns one payout; restaurantID, when set, must own it.
func (s *Service) GetPayout(ctx context.Context, id uuid.UUID) (*ledgerdb.LedgerPayout, error) {
	p, err := s.q.GetPayout(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoPayout
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Upcoming is what a restaurant will get at the next payout, so far.
type Upcoming struct {
	Since              *time.Time `json:"since,omitempty"`
	Orders             int32      `json:"orders"`
	FoodPaise          int64      `json:"food_paise"`
	CommissionPaise    int64      `json:"commission_paise"`
	CommissionGSTPaise int64      `json:"commission_gst_paise"`
	AdsPaise           int64      `json:"ads_paise"` // sponsored listings (#46), before GST
	AdsGSTPaise        int64      `json:"ads_gst_paise"`
	AdjustmentsPaise   int64      `json:"adjustments_paise"`
	NetPaise           int64      `json:"net_paise"`
	TDSPaise           int64      `json:"tds_paise"`
	TCSPaise           int64      `json:"tcs_paise"`
	PayPaise           int64      `json:"pay_paise"`
	// The Monday the next run makes payouts (for the week before it).
	NextRunOn string `json:"next_run_on"`
	HasPAN    bool   `json:"has_pan"`
	BankLast4 string `json:"bank_account_last4,omitempty"`
}

// RestaurantPayouts is the restaurant's Payouts screen.
type RestaurantPayouts struct {
	Upcoming Upcoming `json:"upcoming"`
	Payouts  []Payout `json:"payouts"`
}

// ForRestaurant returns the running total and past payouts (latest 52).
func (s *Service) ForRestaurant(ctx context.Context, restaurantID uuid.UUID, now time.Time) (*RestaurantPayouts, error) {
	rows, err := s.q.OpenTotals(ctx, ledgerdb.OpenTotalsParams{Before: now.Add(24 * time.Hour), RestaurantID: uuid.NullUUID{UUID: restaurantID, Valid: true}})
	if err != nil {
		return nil, err
	}
	b := Billing{RestaurantID: restaurantID}
	if s.restaurants != nil {
		got, err := s.restaurants.Billing(ctx, []uuid.UUID{restaurantID})
		if err != nil {
			return nil, err
		}
		if v, ok := got[restaurantID]; ok {
			b = v
		}
	}
	up := Upcoming{NextRunOn: WeekStart(now).AddDate(0, 0, 7).Format(time.DateOnly), HasPAN: b.HasPAN, BankLast4: b.BankLast4}
	if len(rows) == 1 {
		o := rows[0]
		since := o.FirstAt
		up.Since = &since
		up.Orders, up.FoodPaise, up.CommissionPaise, up.CommissionGSTPaise = o.Orders, o.FoodPaise, o.CommissionPaise, o.CommissionGstPaise
		up.AdsPaise, up.AdsGSTPaise, up.AdjustmentsPaise, up.NetPaise = o.AdsPaise, o.AdsGstPaise, o.AdjustmentsPaise, o.NetPaise
		up.TDSPaise, up.TCSPaise = withheld(s.finance.Get(ctx), b, o.FoodPaise)
		up.PayPaise = max(o.NetPaise-up.TDSPaise-up.TCSPaise, 0)
	}
	list, err := s.q.ListPayouts(ctx, ledgerdb.ListPayoutsParams{RestaurantID: uuid.NullUUID{UUID: restaurantID, Valid: true}, MaxRows: 52})
	if err != nil {
		return nil, err
	}
	out := &RestaurantPayouts{Upcoming: up, Payouts: make([]Payout, len(list))}
	for i, r := range list {
		out.Payouts[i] = toPayout(r)
	}
	return out, nil
}

// GSTSummary is a month's figures for the GST and TDS returns.
type GSTSummary struct {
	Month  string `json:"month"`
	Orders int32  `json:"orders"`
	// Food sold through us and the 5% GST on it we pay under section 9(5).
	FoodPaise    int64 `json:"food_paise"`
	FoodGSTPaise int64 `json:"food_gst_paise"`
	// GST on our own delivery and platform fees (18%).
	FeesGSTPaise int64 `json:"fees_gst_paise"`
	// Commission we charged restaurants and the 18% GST on it.
	CommissionPaise    int64 `json:"commission_paise"`
	CommissionGSTPaise int64 `json:"commission_gst_paise"`
	// Sponsored listings we billed restaurants for and the 18% GST on them.
	AdsPaise    int64 `json:"ads_paise"`
	AdsGSTPaise int64 `json:"ads_gst_paise"`
	// Withheld from payouts made this month.
	TDSPaise  int64 `json:"tds_paise"`
	TCSPaise  int64 `json:"tcs_paise"`
	Payouts   int32 `json:"payouts"`
	PaidPaise int64 `json:"paid_paise"`
	TotalGST  int64 `json:"total_gst_paise"`
}

var errBadMonth = &Error{http.StatusBadRequest, "invalid_request", "month must look like 2027-01"}

// monthRange is the first moment of a month and of the next, India time.
func monthRange(month string) (time.Time, time.Time, error) {
	m, err := time.ParseInLocation("2006-01", month, kolkata)
	if err != nil {
		return time.Time{}, time.Time{}, errBadMonth
	}
	return m, m.AddDate(0, 1, 0), nil
}

// MonthSummary adds up a month for the accountant.
func (s *Service) MonthSummary(ctx context.Context, month string) (*GSTSummary, error) {
	from, to, err := monthRange(month)
	if err != nil {
		return nil, err
	}
	g, err := s.q.GSTSummary(ctx, ledgerdb.GSTSummaryParams{FromAt: from, ToAt: to})
	if err != nil {
		return nil, err
	}
	t, err := s.q.TDSSummary(ctx, ledgerdb.TDSSummaryParams{FromDate: pgDate(utcDate(from)), ToDate: pgDate(utcDate(to.AddDate(0, 0, -1)))})
	if err != nil {
		return nil, err
	}
	return &GSTSummary{
		Month: month, Orders: g.Orders, FoodPaise: g.FoodPaise, FoodGSTPaise: g.FoodGstPaise, FeesGSTPaise: g.FeesGstPaise,
		CommissionPaise: g.CommissionPaise, CommissionGSTPaise: g.CommissionGstPaise,
		AdsPaise: g.AdsPaise, AdsGSTPaise: g.AdsGstPaise,
		TDSPaise: t.TdsPaise, TCSPaise: t.TcsPaise, Payouts: t.Payouts, PaidPaise: t.PaidPaise,
		TotalGST: g.FoodGstPaise + g.FeesGstPaise + g.CommissionGstPaise + g.AdsGstPaise,
	}, nil
}

// utcDate keeps the calendar date of t for a SQL date column.
func utcDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Finance returns the finance settings; SaveFinance changes them.
func (s *Service) Finance(ctx context.Context) Finance { return s.finance.Get(ctx) }

func (s *Service) SaveFinance(ctx context.Context, f Finance, by uuid.UUID) error {
	return s.finance.Put(ctx, f, by)
}
