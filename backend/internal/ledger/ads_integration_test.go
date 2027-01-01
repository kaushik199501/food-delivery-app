package ledger

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeAds struct {
	days   []AdDay
	billed int
	fail   error
}

func (f *fakeAds) Unbilled(context.Context) ([]AdDay, error) { return f.days, nil }
func (f *fakeAds) Billed(_ context.Context, d []AdDay) error {
	if f.fail != nil {
		return f.fail
	}
	f.billed += len(d)
	f.days = nil
	return nil
}

// #46: a day of paid clicks comes off the payout once, with GST, and is on the invoice.
func TestAdSpend(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	r := uuid.New()
	s.SetSettlements(fakeRestaurants{r: {RestaurantID: r, Name: "Aminia", HasPAN: true, BankLast4: "1234", BankIFSC: "SBIN0001234"}}, nil)
	e := order("online", trips.rider)
	e.RestaurantID, e.Status, e.At, e.FoodTaxPaise = r, "delivered", ist("2026-12-15 13:00"), 2600
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	before := balance(t, s, accRestaurant(r).Code)

	day := AdDay{CampaignID: uuid.New(), RestaurantID: r, Day: "2026-12-20", Clicks: 12, SpendPaise: 7200}
	src := &fakeAds{days: []AdDay{day}, fail: errors.New("catalog is down")}
	if err := s.BillAds(ctx, src); err == nil {
		t.Fatal("no error when catalog can't be told")
	}
	src.fail = nil
	if err := s.BillAds(ctx, src); err != nil || src.billed != 1 {
		t.Fatalf("second try: %v, %d billed", err, src.billed)
	}
	if got := before - balance(t, s, accRestaurant(r).Code); got != 7200+1296 {
		t.Fatalf("took %d, want 8496 once", got)
	}
	trial(t, s)

	res, err := s.RunPayouts(ctx, ist("2026-12-16 10:00"), nil, ist("2026-12-21 06:00"))
	if err != nil || res.Payouts != 1 {
		t.Fatalf("run: %+v %v", res, err)
	}
	list, _ := s.ListPayouts(ctx, PayoutFilter{})
	p := list[0]
	if p.AdsPaise != 7200 || p.AdsGSTPaise != 1296 || p.AdjustmentsPaise != 0 || p.Orders != 1 ||
		p.NetPaise != p.FoodPaise-p.CommissionPaise-p.CommissionGSTPaise-8496 {
		t.Fatalf("payout: %+v", p)
	}
	sum, err := s.MonthSummary(ctx, "2026-12")
	if err != nil || sum.AdsPaise != 7200 || sum.TotalGST != sum.FoodGSTPaise+sum.FeesGSTPaise+sum.CommissionGSTPaise+1296 {
		t.Fatalf("month: %+v %v", sum, err)
	}
	if err := s.bookAdDay(ctx, AdDay{CampaignID: uuid.New(), RestaurantID: r, Day: "soon", SpendPaise: 1}); !errors.Is(err, ErrBadEvent) {
		t.Fatalf("bad day: %v", err)
	}
}
