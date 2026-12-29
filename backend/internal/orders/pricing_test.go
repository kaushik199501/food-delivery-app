package orders

import "testing"

func TestCompute(t *testing.T) {
	p := DefaultPricing()
	lines := []Line{{UnitPricePaise: 34000, Quantity: 1}, {UnitPricePaise: 9000, Quantity: 2}} // ₹520
	b, err := p.Compute(lines, 2500, 2000, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Food GST 5% of 52000 = 2600; fees GST 18% of (2500+500) = 540.
	want := Bill{ItemsTotalPaise: 52000, DeliveryFeePaise: 2500, PlatformFeePaise: 500, TaxPaise: 3140, FoodTaxPaise: 2600, TipPaise: 2000, DistanceM: 2500}
	want.TotalPaise = 52000 + 2500 + 500 + 3140 + 2000
	if b != want {
		t.Fatalf("got %+v\nwant %+v", b, want)
	}

	// 5.2 km: 3 km base + ceil(2.2) = 3 extra km.
	if b, _ := p.Compute(lines, 5200, 0, nil, nil); b.DeliveryFeePaise != 2500+3*800 {
		t.Fatalf("delivery fee at 5.2 km: %d", b.DeliveryFeePaise)
	}
	// Capped.
	if b, _ := p.Compute(lines, 9900, 0, nil, nil); b.DeliveryFeePaise != p.MaxDeliveryPaise {
		t.Fatalf("delivery fee not capped: %d", b.DeliveryFeePaise)
	}
	if _, err := p.Compute(lines, 10001, 0, nil, nil); err != ErrTooFar {
		t.Fatalf("want ErrTooFar, got %v", err)
	}
}

func TestComputeFeesAndCoupons(t *testing.T) {
	p := DefaultPricing()
	small := []Line{{UnitPricePaise: 9000, Quantity: 1}} // ₹90, below ₹149
	b, _ := p.Compute(small, 1000, 0, nil, nil)
	if b.SmallCartFeePaise != 1500 || b.SmallCartGapPaise != 5900 {
		t.Fatalf("small cart: %+v", b)
	}
	// Fees GST includes the small-cart fee: 18% of (2500+500+1500) = 810; food 5% of 9000 = 450.
	if b.TaxPaise != 450+810 || b.TotalPaise != 9000+2500+500+1500+1260 {
		t.Fatalf("small cart tax/total: %+v", b)
	}

	p.SurgeOn = true
	b, _ = p.Compute(small, 1000, 0, nil, nil)
	if b.SurgeFeePaise != 2000 || b.SurgeReason != "rain" {
		t.Fatalf("surge: %+v", b)
	}
	p.SurgeOn = false

	big := []Line{{UnitPricePaise: 50000, Quantity: 1}} // ₹500
	// 20% off up to ₹80, restaurant-funded: 10000 capped to 8000.
	b, _ = p.Compute(big, 1000, 0, &Discount{Code: "TWENTY", Kind: "percent", Value: 2000, MaxPaise: 8000, Restaurant: true}, nil)
	if b.DiscountPaise != 8000 || b.RestaurantDiscountPaise != 8000 || b.CouponCode != "TWENTY" {
		t.Fatalf("percent: %+v", b)
	}
	// Food GST on the discounted food: 5% of 42000 = 2100.
	if b.FoodTaxPaise != 2100 {
		t.Fatalf("food tax after discount: %d", b.FoodTaxPaise)
	}
	if sum := b.ItemsTotalPaise + b.DeliveryFeePaise + b.PlatformFeePaise + b.SmallCartFeePaise + b.SurgeFeePaise + b.TaxPaise + b.TipPaise - b.DiscountPaise; sum != b.TotalPaise {
		t.Fatalf("parts %d != total %d", sum, b.TotalPaise)
	}
	// Flat off never goes below zero food.
	b, _ = p.Compute(small, 1000, 0, &Discount{Kind: "flat", Value: 20000}, nil)
	if b.DiscountPaise != 9000 || b.FoodTaxPaise != 0 || b.RestaurantDiscountPaise != 0 {
		t.Fatalf("flat: %+v", b)
	}
	// Free delivery: the delivery fee comes off and so does its GST.
	b, _ = p.Compute(big, 1000, 0, &Discount{Kind: "free_delivery"}, nil)
	if b.DiscountPaise != 2500 || b.TaxPaise != 2500+pct(500, 1800) {
		t.Fatalf("free delivery: %+v", b)
	}
}

func TestPricingValidate(t *testing.T) {
	p := DefaultPricing()
	p.SurgeOn, p.SurgeReason = true, "festival"
	if p.Validate() == nil {
		t.Fatal("unknown surge reason accepted")
	}
	p.SurgeReason = "demand"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.SmallCartFeePaise = 9000
	if p.Validate() == nil {
		t.Fatal("₹90 small-cart fee accepted")
	}
}

func TestDistance(t *testing.T) {
	// Park Street to Esplanade, about 1.23 km.
	if d := DistanceM(22.5535, 88.3520, 22.5646, 88.3510); d < 1200 || d > 1260 {
		t.Fatalf("unexpected distance %d", d)
	}
}

func TestTransitions(t *testing.T) {
	ok := [][3]string{
		{StatusPlaced, StatusAccepted, ActorRestaurant},
		{StatusPlaced, StatusCancelled, ActorCustomer},
		{StatusReady, StatusPickedUp, ActorRestaurant},
		{StatusPickedUp, StatusDelivered, ActorRider},
	}
	bad := [][3]string{
		{StatusReady, StatusCancelled, ActorCustomer}, // kitchen started (accepted: only in the free-cancel time, see rules_test.go)
		{StatusPlaced, StatusAccepted, ActorCustomer},
		{StatusPlaced, StatusDelivered, ActorRider},
		{StatusDelivered, StatusCancelled, ActorAdmin},
		{StatusPickedUp, StatusDelivered, ActorRestaurant},
		{StatusScheduled, StatusAccepted, ActorRestaurant},
	}
	for _, c := range ok {
		if !CanTransition(c[0], c[1], c[2]) {
			t.Errorf("%v should be allowed", c)
		}
	}
	for _, c := range bad {
		if CanTransition(c[0], c[1], c[2]) {
			t.Errorf("%v should be refused", c)
		}
	}
}

func TestComputeMember(t *testing.T) {
	p := DefaultPricing()
	m := &Benefits{FreeDelivery: true, FreeDeliveryMinPaise: 19900, DiscountBps: 1000, DiscountMaxPaise: 5000, DiscountMinPaise: 29900}
	cart := func(paise int64) []Line { return []Line{{UnitPricePaise: paise, Quantity: 1}} }

	// Under both minimums the membership gives nothing.
	b, _ := p.Compute(cart(15000), 1000, 0, nil, m)
	if b.DiscountPaise != 0 || b.MemberSavingPaise != 0 {
		t.Fatalf("below the minimums: %+v", b)
	}
	// Free delivery from ₹199, the discount only from ₹299.
	b, _ = p.Compute(cart(20000), 1000, 0, nil, m)
	if b.DiscountPaise != 2500 || b.DeliveryDiscountPaise != 2500 || b.MemberSavingPaise != 2500 {
		t.Fatalf("free delivery: %+v", b)
	}
	// 10% of ₹400, no GST on what isn't charged.
	b, _ = p.Compute(cart(40000), 1000, 1000, nil, m)
	if b.DiscountPaise != 6500 || b.MemberSavingPaise != 6500 || b.FoodTaxPaise != 1800 || b.TaxPaise != 1800+90 {
		t.Fatalf("both: %+v", b)
	}
	if b.TotalPaise != 40000+2500+500+1890+1000-6500 {
		t.Fatalf("total %d", b.TotalPaise)
	}
	// The cap.
	if b, _ = p.Compute(cart(90000), 1000, 0, nil, m); b.MemberSavingPaise != 5000+2500 {
		t.Fatalf("cap: %+v", b)
	}
	// Surge is still charged.
	s := p
	s.SurgeOn = true
	if b, _ = s.Compute(cart(20000), 1000, 0, nil, m); b.SurgeFeePaise != 2000 || b.DeliveryDiscountPaise != 2500 {
		t.Fatalf("surge: %+v", b)
	}

	// A bigger coupon replaces the food discount; free delivery stays.
	b, _ = p.Compute(cart(40000), 1000, 0, &Discount{Code: "HUNDRED", Kind: "flat", Value: 10000, Restaurant: true}, m)
	if b.CouponCode != "HUNDRED" || b.DiscountPaise != 12500 || b.MemberSavingPaise != 2500 || b.RestaurantDiscountPaise != 10000 {
		t.Fatalf("bigger coupon: %+v", b)
	}
	// A smaller one, and a free-delivery one, add nothing and are left out.
	for _, d := range []*Discount{{Code: "TEN", Kind: "flat", Value: 1000, Restaurant: true}, {Code: "SHIP", Kind: "free_delivery"}} {
		b, _ = p.Compute(cart(40000), 1000, 0, d, m)
		if b.CouponCode != "" || b.DiscountPaise != 6500 || b.MemberSavingPaise != 6500 || b.RestaurantDiscountPaise != 0 {
			t.Fatalf("%s: %+v", d.Code, b)
		}
	}
	// Under the membership's minimum a free-delivery coupon still works.
	b, _ = p.Compute(cart(15000), 1000, 0, &Discount{Code: "SHIP", Kind: "free_delivery"}, m)
	if b.CouponCode != "SHIP" || b.DiscountPaise != 2500 || b.MemberSavingPaise != 0 {
		t.Fatalf("free-delivery coupon: %+v", b)
	}
}
