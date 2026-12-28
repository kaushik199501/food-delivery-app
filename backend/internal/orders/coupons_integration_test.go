package orders

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCoupons(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cid, _ := f.customer.UserID()
	admin := uuid.New()

	// Field errors come back together.
	_, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "a b", Kind: "flat", Value: 5000, FundedBy: "restaurant"}, admin)
	e := wantErr(t, err, "invalid_request")
	for _, k := range []string{"code", "title", "min_order_paise", "restaurant_id"} {
		if e.Fields[k] == "" {
			t.Errorf("no field error for %s: %v", k, e.Fields)
		}
	}

	limit := int32(1)
	// 20% off up to ₹100, paid for by the restaurant, on orders of ₹300+.
	rest, err := f.svc.CreateCoupon(ctx, CouponInput{Code: " handi20 ", Title: "20% off at Nawabi Handi", Kind: "percent", Value: 2000,
		MaxDiscountPaise: 10000, MinOrderPaise: 30000, FundedBy: "restaurant", RestaurantID: &f.restaurant, IsPublic: true, IsActive: true}, admin)
	if err != nil {
		t.Fatal(err)
	}
	if rest.Code != "HANDI20" || !rest.LiveNow {
		t.Fatalf("coupon: %+v", rest)
	}
	if _, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "HANDI20", Title: "Again", Kind: "free_delivery", FundedBy: "platform", IsActive: true}, admin); wantErr(t, err, "invalid_request").Fields["code"] == "" {
		t.Fatal("duplicate code accepted")
	}
	// Free delivery for a first order, one use in all.
	if _, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "WELCOME", Title: "Free delivery on your first order", Kind: "free_delivery",
		FundedBy: "platform", FirstOrderOnly: true, TotalLimit: &limit, IsPublic: true, IsActive: true}, admin); err != nil {
		t.Fatal(err)
	}
	// A private code: works when typed, never listed.
	if _, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "SECRET50", Title: "₹50 off", Kind: "flat", Value: 5000, MinOrderPaise: 5000,
		FundedBy: "platform", IsActive: true}, admin); err != nil {
		t.Fatal(err)
	}

	// The cart (₹940 of food) lists the public offers, best saving first.
	q, err := f.svc.Quote(ctx, cid, f.cart())
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Offers) != 2 || q.Offers[0].Code != "HANDI20" || q.Offers[0].SavingsPaise != 10000 || q.Offers[1].Code != "WELCOME" {
		t.Fatalf("offers: %+v", q.Offers)
	}

	// Applying one: the bill carries it and the restaurant's share.
	c := f.cart()
	c.CouponCode = "handi20"
	q, err = f.svc.Quote(ctx, cid, c)
	if err != nil {
		t.Fatal(err)
	}
	if q.Coupon == nil || !q.Coupon.Applied || q.Bill.DiscountPaise != 10000 || q.Bill.RestaurantDiscountPaise != 10000 {
		t.Fatalf("applied: %+v %+v", q.Coupon, q.Bill)
	}

	// Too little food: the quote says how much more, and placing refuses.
	small := c
	small.Lines = []CartLine{{ItemID: f.kebab, Quantity: 1}}
	q, err = f.svc.Quote(ctx, cid, small)
	if err != nil {
		t.Fatal(err)
	}
	if q.Coupon.Applied || q.Coupon.Problem != CouponMinOrder || q.Coupon.GapPaise != 4000 || q.Bill.DiscountPaise != 0 {
		t.Fatalf("min order: %+v %+v", q.Coupon, q.Bill)
	}
	_, err = f.svc.Place(ctx, cid, PlaceRequest{Cart: small, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	wantErr(t, err, "coupon_invalid")

	// Unknown code.
	c2 := f.cart()
	c2.CouponCode = "NOPE"
	if q, _ := f.svc.Quote(ctx, cid, c2); q.Coupon.Problem != CouponNotFound {
		t.Fatalf("unknown: %+v", q.Coupon)
	}

	// Place with it: the order keeps the coupon, and the customer's one use is gone.
	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if o.Bill.CouponCode != "HANDI20" || o.Bill.DiscountPaise != 10000 || o.Bill.RestaurantDiscountPaise != 10000 {
		t.Fatalf("order bill: %+v", o.Bill)
	}
	q, _ = f.svc.Quote(ctx, cid, c)
	if q.Coupon.Problem != CouponUsedUp {
		t.Fatalf("second use: %+v", q.Coupon)
	}
	// Not their first order any more, so WELCOME is gone from the list too.
	if len(q.Offers) != 0 {
		t.Fatalf("offers after an order: %+v", q.Offers)
	}
	// Another customer can still use it.
	other, _ := f.other.UserID()
	if q, _ := f.svc.Quote(ctx, other, c); !q.Coupon.Applied {
		t.Fatalf("other customer: %+v", q.Coupon)
	}

	// Cancelling gives the use back.
	if _, err := f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "changed my mind"}); err != nil {
		t.Fatal(err)
	}
	if q, _ := f.svc.Quote(ctx, cid, c); !q.Coupon.Applied {
		t.Fatalf("after cancel: %+v", q.Coupon)
	}

	// Private code works when typed.
	c3 := f.cart()
	c3.CouponCode = "secret50"
	if q, _ := f.svc.Quote(ctx, cid, c3); !q.Coupon.Applied || q.Bill.DiscountPaise != 5000 || q.Bill.RestaurantDiscountPaise != 0 {
		t.Fatalf("private: %+v %+v", q.Coupon, q.Bill)
	}

	// Ending a coupon takes it out at once.
	past := time.Now().Add(-time.Hour)
	in := CouponInput{Title: rest.Title, Kind: rest.Kind, Value: rest.Value, MaxDiscountPaise: rest.MaxDiscountPaise, MinOrderPaise: rest.MinOrderPaise,
		FundedBy: rest.FundedBy, RestaurantID: rest.RestaurantID, IsPublic: true, IsActive: true, EndsAt: &past}
	upd, err := f.svc.UpdateCoupon(ctx, rest.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if upd.LiveNow || upd.Code != "HANDI20" || upd.Uses != 0 {
		t.Fatalf("updated: %+v", upd)
	}
	if q, _ := f.svc.Quote(ctx, cid, c); q.Coupon.Problem != CouponExpired {
		t.Fatalf("ended: %+v", q.Coupon)
	}

	// Card badges: WELCOME everywhere; HANDI20 ended, so no restaurant badge.
	b, err := f.svc.Badges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Everywhere) != 1 || b.Everywhere[0].Code != "WELCOME" || len(b.ByRestaurant) != 0 {
		t.Fatalf("badges: %+v", b)
	}

	list, err := f.svc.ListCoupons(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("list: %v %+v", err, list)
	}
}

func TestCouponLastUse(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	one := int32(1)
	if _, err := f.svc.CreateCoupon(ctx, CouponInput{Code: "ONLYONE", Title: "₹50 off", Kind: "flat", Value: 5000, MinOrderPaise: 5000,
		FundedBy: "platform", TotalLimit: &one, IsActive: true}, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	c := f.cart()
	c.CouponCode = "ONLYONE"
	a, _ := f.customer.UserID()
	b, _ := f.other.UserID()
	// Both carts were quoted while the coupon was free; only one order gets it.
	errs := make(chan error, 2)
	for _, id := range []uuid.UUID{a, b} {
		go func() {
			_, err := f.svc.Place(ctx, id, PlaceRequest{Cart: c, PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
			errs <- err
		}()
	}
	ok := 0
	for range 2 {
		if err := <-errs; err == nil {
			ok++
		} else {
			wantErr(t, err, "coupon_invalid")
		}
	}
	if ok != 1 {
		t.Fatalf("%d orders got the last use", ok)
	}
}
