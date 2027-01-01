package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestRestaurantOffers(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	in := func(code string) NewOffer {
		ends := time.Now().AddDate(0, 0, 7)
		return NewOffer{Code: code, Title: "20% off for you", Kind: "percent", Value: 2000, MaxDiscountPaise: 10000, MinOrderPaise: 20000, PerUserLimit: 5, EndsAt: &ends}
	}

	// Only this outlet's owner.
	manager := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRestaurantManager, Scope: &f.restaurant}}}
	_, err := f.svc.CreateRestaurantOffer(ctx, manager, f.restaurant, in("NOPE"))
	wantErr(t, err, "forbidden")
	_, err = f.svc.RestaurantOffers(ctx, f.other, f.restaurant)
	wantErr(t, err, "forbidden")

	// The platform's limits come back per field, all at once.
	bad := in("BIG")
	far := time.Now().AddDate(1, 0, 0)
	bad.Value, bad.MaxDiscountPaise, bad.EndsAt, bad.Title = 9000, 0, &far, "Call 9830012345"
	_, err = f.svc.CreateRestaurantOffer(ctx, f.owner, f.restaurant, bad)
	e := wantErr(t, err, "invalid_request")
	for _, k := range []string{"value", "max_discount_paise", "ends_at", "title"} {
		if e.Fields[k] == "" {
			t.Errorf("no field error for %s: %v", k, e.Fields)
		}
	}
	bad = in("FREE")
	bad.Kind = "free_delivery"
	_, err = f.svc.CreateRestaurantOffer(ctx, f.owner, f.restaurant, bad)
	if wantErr(t, err, "invalid_request").Fields["kind"] == "" {
		t.Fatal("free delivery accepted")
	}

	// Two offers: one for everybody, one for people new here. The customer
	// has no order yet, so both show in the cart.
	all, err := f.svc.CreateRestaurantOffer(ctx, f.owner, f.restaurant, in("all20"))
	if err != nil || all.Code != "ALL20" || !all.LiveNow || !all.SelfServe || all.FundedBy != "restaurant" {
		t.Fatalf("create: %+v %v", all, err)
	}
	fresh := in("NEW20")
	fresh.NewHereOnly = true
	if _, err := f.svc.CreateRestaurantOffer(ctx, f.owner, f.restaurant, fresh); err != nil {
		t.Fatal(err)
	}
	q, err := f.svc.Quote(ctx, cid, f.cart())
	if err != nil || len(q.Offers) != 2 {
		t.Fatalf("offers: %+v %v", q, err)
	}

	order := func(code string) (*OrderView, error) {
		cart := f.cart()
		cart.CouponCode = code
		o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: cart, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
		if err != nil {
			return nil, err
		}
		if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET status = 'delivered' WHERE id = $1`, o.ID); err != nil {
			t.Fatal(err)
		}
		return o, nil
	}
	first, err := order("NEW20")
	if err != nil || first.Bill.DiscountPaise != 10000 {
		t.Fatalf("first: %+v %v", first, err)
	}
	// Not new any more: the code says why, the list drops it, the order is refused.
	cart := f.cart()
	cart.CouponCode = "NEW20"
	q, err = f.svc.Quote(ctx, cid, cart)
	if err != nil || q.Coupon == nil || q.Coupon.Problem != CouponNewHere || len(q.Offers) != 1 {
		t.Fatalf("second: %+v %v", q, err)
	}
	_, err = order("NEW20")
	wantErr(t, err, "coupon_invalid")
	if _, err := order("ALL20"); err != nil {
		t.Fatal(err)
	}

	page, err := f.svc.RestaurantOffers(ctx, f.owner, f.restaurant)
	if err != nil || len(page.Offers) != 2 {
		t.Fatalf("page: %+v %v", page, err)
	}
	n, a := page.Offers[0], page.Offers[1]
	if n.Code != "NEW20" {
		n, a = a, n
	}
	if n.NewCustomers != 1 || n.Delivered != 1 || a.NewCustomers != 0 || a.Delivered != 1 || a.DiscountGivenPaise != 10000 || a.SalesPaise != first.Bill.ItemsTotalPaise-10000 {
		t.Fatalf("results: %+v / %+v", n, a)
	}

	// Pause, then our team stops it: the owner can't bring it back.
	change := func(active bool) error {
		return f.svc.ChangeRestaurantOffer(ctx, f.owner, f.restaurant, all.ID, OfferChange{IsActive: active, EndsAt: all.EndsAt})
	}
	if err := change(false); err != nil {
		t.Fatal(err)
	}
	if q, err = f.svc.Quote(ctx, cid, f.cart()); err != nil || len(q.Offers) != 0 {
		t.Fatalf("paused but offered: %+v %v", q.Offers, err)
	}
	if err := change(true); err != nil {
		t.Fatal(err)
	}
	stop := CouponInput{Title: all.Title, Kind: all.Kind, Value: all.Value, MaxDiscountPaise: all.MaxDiscountPaise, MinOrderPaise: all.MinOrderPaise,
		FundedBy: "restaurant", RestaurantID: &f.restaurant, PerUserLimit: 5, IsPublic: true, EndsAt: all.EndsAt}
	if v, err := f.svc.UpdateCoupon(ctx, all.ID, stop); err != nil || !v.Stopped {
		t.Fatalf("stop: %+v %v", v, err)
	}
	wantErr(t, change(true), "offer_stopped")
	wantErr(t, f.svc.ChangeRestaurantOffer(ctx, f.owner, f.restaurant, uuid.New(), OfferChange{}), "not_found")

	// Not more at once than the limit, and none while offers are off.
	if _, err := f.svc.SetOfferLimits(ctx, OfferLimits{Enabled: true, MaxPercent: 60, MaxOffPaise: 30000, MaxLive: 1, MaxDays: 60}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateRestaurantOffer(ctx, f.owner, f.restaurant, in("THIRD"))
	wantErr(t, err, "too_many_offers")
	_, err = f.svc.SetOfferLimits(ctx, OfferLimits{Enabled: true, MaxPercent: 200, MaxOffPaise: 30000, MaxLive: 1, MaxDays: 60}, uuid.New())
	wantErr(t, err, "invalid_request")
}
