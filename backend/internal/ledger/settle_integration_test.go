package ledger

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeRestaurants map[uuid.UUID]Billing

func (f fakeRestaurants) Billing(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error) {
	out := map[uuid.UUID]Billing{}
	for _, id := range ids {
		if b, ok := f[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

func ist(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, kolkata)
	if err != nil {
		panic(err)
	}
	return t
}

// #25: a week of orders becomes payouts with commission invoices, TDS, and
// carried-forward weeks; sending books the payout and the ledger still balances.
func TestWeeklyPayouts(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	fifteen := int32(1500)
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	s.SetSettlements(fakeRestaurants{
		a: {RestaurantID: a, Name: "Aminia", LegalName: "Aminia Foods", HasPAN: true, BankLast4: "1234", BankIFSC: "SBIN0001234", CommissionBPS: &fifteen},
		b: {RestaurantID: b, Name: "Bhojohori", HasPAN: true, BankLast4: "5678", BankIFSC: "HDFC0001234"},
		c: {RestaurantID: c, Name: "Chowman", BankLast4: "0000", BankIFSC: "ICIC0001234"},
	}, nil)

	deliver := func(r uuid.UUID, at time.Time) OrderEvent {
		t.Helper()
		e := order("online", trips.rider)
		e.RestaurantID, e.Status, e.At, e.FoodTaxPaise = r, "delivered", at, 2600
		if err := s.HandleOrderEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	// Week of Monday 14 Dec 2026.
	deliver(a, ist("2026-12-14 12:00"))
	deliver(a, ist("2026-12-20 23:50"))
	deliver(a, ist("2026-12-21 00:10")) // next week
	deliver(c, ist("2026-12-16 13:00"))
	// Bhojohori sold once and was fined more than it earned: carried over.
	deliver(b, ist("2026-12-15 13:00"))
	pen := order("online", trips.rider)
	pen.RestaurantID, pen.Status, pen.Fault, pen.RestaurantPenaltyPaise, pen.PaymentStatus, pen.RefundPaise, pen.At =
		b, "cancelled", "restaurant", 52000, "refunded", 60140, ist("2026-12-17 20:00")
	if err := s.HandleOrderEvent(ctx, pen); err != nil {
		t.Fatal(err)
	}

	week := ist("2026-12-16 10:00")
	var e *Error
	if _, err := s.RunPayouts(ctx, week, nil, ist("2026-12-20 23:59")); !errors.As(err, &e) || e.Code != "week_not_over" {
		t.Fatalf("early run: %v", err)
	}
	res, err := s.RunPayouts(ctx, week, nil, ist("2026-12-21 06:00"))
	if err != nil {
		t.Fatal(err)
	}
	if res.PeriodStart != "2026-12-14" || res.Payouts != 2 || res.Carried != 1 {
		t.Fatalf("run: %+v", res)
	}
	if _, err := s.RunPayouts(ctx, week, nil, ist("2026-12-21 07:00")); !errors.As(err, &e) || e.Code != "already_run" {
		t.Fatalf("second run: %v", err)
	}

	list, err := s.ListPayouts(ctx, PayoutFilter{Week: &week})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Payout{}
	for _, p := range list {
		byName[p.RestaurantName] = p
	}
	pa := byName["Aminia"]
	// Two orders of ₹520 at Aminia's 15%: commission 7800 each, GST 1404 each.
	if pa.Orders != 2 || pa.FoodPaise != 104000 || pa.CommissionPaise != 15600 || pa.CommissionGSTPaise != 2808 ||
		pa.NetPaise != 104000-15600-2808 || pa.TDSPaise != 104 || pa.PayPaise != pa.NetPaise-104 || pa.FoodGSTPaise != 5200 {
		t.Fatalf("Aminia payout: %+v", pa)
	}
	pc := byName["Chowman"]
	// No PAN: 5% TDS.
	if pc.TDSPaise != 2600 || pc.CommissionPaise != 10400 {
		t.Fatalf("Chowman payout: %+v", pc)
	}
	if !strings.HasPrefix(pa.InvoiceNo, "CI/2627/00000") || pa.InvoiceNo == pc.InvoiceNo || pa.InvoiceDate != "2026-12-21" {
		t.Fatalf("invoice numbers %s %s %s", pa.InvoiceNo, pc.InvoiceNo, pa.InvoiceDate)
	}

	// Aminia's restaurant screen: the late order waits for next week.
	rp, err := s.ForRestaurant(ctx, a, ist("2026-12-22 10:00"))
	if err != nil {
		t.Fatal(err)
	}
	if rp.Upcoming.Orders != 1 || len(rp.Payouts) != 1 || rp.Upcoming.NextRunOn != "2026-12-28" {
		t.Fatalf("restaurant view: %+v", rp)
	}

	sent, err := s.SendPayouts(ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if sent.Paid != 1 || sent.Failed != 1 {
		t.Fatalf("send: %+v", sent)
	}
	failed, _ := s.ListPayouts(ctx, PayoutFilter{Status: "failed"})
	if len(failed) != 1 || !strings.Contains(failed[0].Failure, "0000") {
		t.Fatalf("failed payouts: %+v", failed)
	}
	if err := s.MarkPaid(ctx, failed[0].ID, "UTR123456789"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkPaid(ctx, failed[0].ID, "UTR123456789"); !errors.As(err, &e) || e.Code != "already_paid" {
		t.Fatalf("paid twice: %v", err)
	}

	// Aminia is owed only next week's order; tax withheld is a liability.
	sp := DefaultRules()
	sp.CommissionBasisPoints = 1500
	if got := balance(t, s, accRestaurant(a).Code); got != sp.SplitItems(52000).RestaurantPaise {
		t.Fatalf("Aminia payable after payout: %d", got)
	}
	if got := balance(t, s, accTDSPayable.Code); got != 104+2600 {
		t.Fatalf("TDS payable %d", got)
	}
	trial(t, s)

	sum, err := s.MonthSummary(ctx, "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Orders != 5 || sum.FoodGSTPaise != 5*2600 || sum.FeesGSTPaise != 5*540 || sum.TDSPaise != 2704 || sum.Payouts != 2 {
		t.Fatalf("summary: %+v", sum)
	}
	var buf bytes.Buffer
	if err := s.ExportSales(ctx, &buf, "2026-12-14", "2026-12-20"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(buf.String(), "\n"); n != 1+5 { // header, 4 sales, 1 penalty
		t.Fatalf("sales export has %d lines:\n%s", n, buf.String())
	}
	buf.Reset()
	if err := s.ExportPayouts(ctx, &buf, "2026-12-01", "2026-12-31"); err != nil || strings.Count(buf.String(), "\n") != 3 {
		t.Fatalf("payouts export: %v\n%s", err, buf.String())
	}
}
