package orders

import (
	"context"
	"fmt"
	"github.com/kaushik199501/food-delivery-app/backend/internal/payments"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func TestAdminListAndPricing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.pool.Exec(ctx, `TRUNCATE orders.settings`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.svc.pool.Exec(context.Background(), `TRUNCATE orders.settings`) })
	cid, _ := f.customer.UserID()

	var codes []string
	for i := range 3 {
		o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: fmt.Sprintf("admin-list-%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, o.Code)
	}

	page, more, err := f.svc.AdminList(ctx, AdminFilter{}, httpx.Page{Limit: 2})
	if err != nil || len(page) != 2 || !more {
		t.Fatalf("page 1: %d orders, more=%v, err=%v", len(page), more, err)
	}
	if page[0].Code != codes[2] || len(page[0].Items) != 2 {
		t.Fatalf("want newest first with items, got %s (%d items)", page[0].Code, len(page[0].Items))
	}
	rest, more, _ := f.svc.AdminList(ctx, AdminFilter{}, httpx.Page{Limit: 2, Offset: 2})
	if len(rest) != 1 || more {
		t.Fatalf("page 2: %d orders, more=%v", len(rest), more)
	}
	byCode, _, _ := f.svc.AdminList(ctx, AdminFilter{Code: " " + codes[0]}, httpx.Page{Limit: 10})
	if len(byCode) != 1 || byCode[0].Code != codes[0] {
		t.Fatalf("by code: %+v", byCode)
	}
	none, _, _ := f.svc.AdminList(ctx, AdminFilter{Status: StatusDelivered, RestaurantID: f.restaurant}, httpx.Page{Limit: 10})
	if len(none) != 0 {
		t.Fatalf("delivered filter: %d", len(none))
	}

	// Fees: a bad value is refused, a good one changes the next quote at once.
	before, err := f.svc.Quote(ctx, uuid.Nil, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	bad := f.svc.Pricing(ctx)
	bad.PlatformFeePaise = -1
	if _, err := f.svc.SetPricing(ctx, bad, uuid.New()); err == nil {
		t.Fatal("negative platform fee accepted")
	} else {
		wantErr(t, err, "invalid_request")
	}
	p := f.svc.Pricing(ctx)
	p.PlatformFeePaise = 900
	p.FoodGSTBasisPoints = 0 // not admin-managed: must be ignored
	saved, err := f.svc.SetPricing(ctx, p, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if saved.FoodGSTBasisPoints != DefaultPricing().FoodGSTBasisPoints {
		t.Fatalf("GST changed through admin settings: %d", saved.FoodGSTBasisPoints)
	}
	after, err := f.svc.Quote(ctx, uuid.Nil, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if before.Bill.PlatformFeePaise != 500 || after.Bill.PlatformFeePaise != 900 {
		t.Fatalf("platform fee %d -> %d, want 500 -> 900", before.Bill.PlatformFeePaise, after.Bill.PlatformFeePaise)
	}

	// Rain: the surge switch adds the fee to the next quote.
	p.SurgeOn, p.SurgeReason = true, "rain"
	if _, err := f.svc.SetPricing(ctx, p, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if q, _ := f.svc.Quote(ctx, uuid.Nil, f.cart()); q.Bill.SurgeFeePaise != 2000 || q.Bill.SurgeReason != "rain" {
		t.Fatalf("surge: %+v", q.Bill)
	}
	p.SurgeOn = false
	if _, err := f.svc.SetPricing(ctx, p, uuid.New()); err != nil {
		t.Fatal(err)
	}

	// A new service instance (another server) reads the saved value.
	other := NewService(f.svc.pool, f.cat, DefaultPricing(), payments.NewService(f.svc.pool, f.sim, nil, f.svc.log), f.svc.log)
	if got := other.Pricing(ctx).PlatformFeePaise; got != 900 {
		t.Fatalf("other instance sees %d", got)
	}
}
