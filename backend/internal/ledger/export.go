package ledger

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

// Finance exports for the accountant (#25), as CSV with amounts in rupees.

var errBadRange = &Error{http.StatusBadRequest, "invalid_request", "from and to are dates like 2027-01-31, at most 92 days apart"}

// dateRange parses an inclusive India-time date range.
func dateRange(from, to string) (time.Time, time.Time, error) {
	f, err1 := time.ParseInLocation(time.DateOnly, from, kolkata)
	t, err2 := time.ParseInLocation(time.DateOnly, to, kolkata)
	if err1 != nil || err2 != nil || t.Before(f) || t.Sub(f) > 92*24*time.Hour {
		return time.Time{}, time.Time{}, errBadRange
	}
	return f, t.AddDate(0, 0, 1), nil
}

func amount(p int64) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}

// cell guards text against spreadsheet formula injection.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

var lineHeader = []string{"date", "order_code", "order_id", "restaurant_id", "kind", "food", "food_gst_9_5", "fees_gst", "commission", "commission_gst", "restaurant_net", "payout_id"}

func lineRecord(l ledgerdb.LedgerRestaurantLine) []string {
	payout := ""
	if l.PayoutID.Valid {
		payout = l.PayoutID.UUID.String()
	}
	return []string{l.At.In(kolkata).Format("2006-01-02 15:04"), cell(l.OrderCode), l.OrderID.String(), l.RestaurantID.String(), l.Kind,
		amount(l.FoodPaise), amount(l.FoodGstPaise), amount(l.FeesGstPaise), amount(l.CommissionPaise), amount(l.CommissionGstPaise), amount(l.NetPaise), payout}
}

// ExportSales writes every order line between two dates (inclusive).
func (s *Service) ExportSales(ctx context.Context, w io.Writer, from, to string) error {
	f, t, err := dateRange(from, to)
	if err != nil {
		return err
	}
	rows, err := s.q.LinesBetween(ctx, ledgerdb.LinesBetweenParams{FromAt: f, ToAt: t})
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	_ = cw.Write(lineHeader)
	for _, l := range rows {
		_ = cw.Write(lineRecord(l))
	}
	cw.Flush()
	return cw.Error()
}

// ExportPayouts writes every payout (commission invoice) dated in the range.
func (s *Service) ExportPayouts(ctx context.Context, w io.Writer, from, to string) error {
	f, t, err := dateRange(from, to)
	if err != nil {
		return err
	}
	rows, err := s.q.PayoutsBetween(ctx, ledgerdb.PayoutsBetweenParams{FromDate: pgDate(f), ToDate: pgDate(t.AddDate(0, 0, -1))})
	if err != nil {
		return err
	}
	fin := s.finance.Get(ctx)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"invoice_no", "invoice_date", "restaurant", "legal_name", "gstin", "period_start", "period_end", "orders", "food",
		"commission", "ads", "cgst", "sgst", "igst", "adjustments", "net", "tds", "tcs", "paid", "status", "utr"})
	for _, r := range rows {
		p := toPayout(r)
		var b Billing
		_ = json.Unmarshal(r.Billing, &b)
		tax := splitGST(r.CommissionGstPaise+r.AdsGstPaise, fin.StateCode, b.GSTIN)
		_ = cw.Write([]string{p.InvoiceNo, p.InvoiceDate, cell(b.Name), cell(b.LegalName), b.GSTIN, p.PeriodStart, p.PeriodEnd, fmt.Sprint(p.Orders),
			amount(p.FoodPaise), amount(p.CommissionPaise), amount(p.AdsPaise), amount(tax.CGST), amount(tax.SGST), amount(tax.IGST), amount(p.AdjustmentsPaise),
			amount(p.NetPaise), amount(p.TDSPaise), amount(p.TCSPaise), amount(p.PayPaise), p.Status, cell(p.Reference)})
	}
	cw.Flush()
	return cw.Error()
}

// ExportPayoutLines writes the orders behind one payout (the restaurant's statement).
func (s *Service) ExportPayoutLines(ctx context.Context, w io.Writer, payoutID uuid.UUID) error {
	rows, err := s.q.PayoutLines(ctx, uuid.NullUUID{UUID: payoutID, Valid: true})
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	_ = cw.Write(lineHeader)
	for _, l := range rows {
		_ = cw.Write(lineRecord(l))
	}
	cw.Flush()
	return cw.Error()
}
