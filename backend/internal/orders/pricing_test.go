package orders

import "testing"

func TestCompute(t *testing.T) {
	p := DefaultPricing()
	lines := []Line{{UnitPricePaise: 34000, Quantity: 1}, {UnitPricePaise: 9000, Quantity: 2}} // ₹520
	b, err := p.Compute(lines, 2500, 2000, nil)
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
	if b, _ := p.Compute(lines, 5200, 0, nil); b.DeliveryFeePaise != 2500+3*800 {
		t.Fatalf("delivery fee at 5.2 km: %d", b.DeliveryFeePaise)
	}
	// Capped.
	if b, _ := p.Compute(lines, 9900, 0, nil); b.DeliveryFeePaise != p.MaxDeliveryPaise {
		t.Fatalf("delivery fee not capped: %d", b.DeliveryFeePaise)
	}
	if _, err := p.Compute(lines, 10001, 0, nil); err != ErrTooFar {
		t.Fatalf("want ErrTooFar, got %v", err)
	}
}

func TestComputeFeesAndCoupons(t *testing.T) {
	p := DefaultPricing()
	small := []Line{{UnitPricePaise: 9000, Quantity: 1}} // ₹90, below ₹149
	b, _ := p.Compute(small, 1000, 0, nil)
	if b.SmallCartFeePaise != 1500 || b.SmallCartGapPaise != 5900 {
		t.Fatalf("small cart: %+v", b)
	}
	// Fees GST includes the small-cart fee: 18% of (2500+500+1500) = 810; food 5% of 9000 = 450.
	if b.TaxPaise != 450+810 || b.TotalPaise != 9000+2500+500+1500+1260 {
		t.Fatalf("small cart tax/total: %+v", b)
	}

	p.SurgeOn = true
	b, _ = p.Compute(small, 1000, 0, nil)
	if b.SurgeFeePaise != 2000 || b.SurgeReason != "rain" {
		t.Fatalf("surge: %+v", b)
	}
	p.SurgeOn = false

	big := []Line{{UnitPricePaise: 50000, Quantity: 1}} // ₹500
	// 20% off up to ₹80, restaurant-funded: 10000 capped to 8000.
	b, _ = p.Compute(big, 1000, 0, &Discount{Code: "TWENTY", Kind: "percent", Value: 2000, MaxPaise: 8000, Restaurant: true})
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
	b, _ = p.Compute(small, 1000, 0, &Discount{Kind: "flat", Value: 20000})
	if b.DiscountPaise != 9000 || b.FoodTaxPaise != 0 || b.RestaurantDiscountPaise != 0 {
		t.Fatalf("flat: %+v", b)
	}
	// Free delivery: the delivery fee comes off and so does its GST.
	b, _ = p.Compute(big, 1000, 0, &Discount{Kind: "free_delivery"})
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
