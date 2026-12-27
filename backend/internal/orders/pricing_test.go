package orders

import "testing"

func TestCompute(t *testing.T) {
	p := DefaultPricing()
	lines := []Line{{UnitPricePaise: 34000, Quantity: 1}, {UnitPricePaise: 9000, Quantity: 2}} // ₹520
	b, err := p.Compute(lines, 2500, 2000)
	if err != nil {
		t.Fatal(err)
	}
	// Food GST 5% of 52000 = 2600; fees GST 18% of (2500+500) = 540.
	want := Bill{ItemsTotalPaise: 52000, DeliveryFeePaise: 2500, PlatformFeePaise: 500, TaxPaise: 3140, TipPaise: 2000, DistanceM: 2500}
	want.TotalPaise = 52000 + 2500 + 500 + 3140 + 2000
	if b != want {
		t.Fatalf("got %+v\nwant %+v", b, want)
	}

	// 5.2 km: 3 km base + ceil(2.2) = 3 extra km.
	if b, _ := p.Compute(lines, 5200, 0); b.DeliveryFeePaise != 2500+3*800 {
		t.Fatalf("delivery fee at 5.2 km: %d", b.DeliveryFeePaise)
	}
	// Capped.
	if b, _ := p.Compute(lines, 9900, 0); b.DeliveryFeePaise != p.MaxDeliveryPaise {
		t.Fatalf("delivery fee not capped: %d", b.DeliveryFeePaise)
	}
	if _, err := p.Compute(lines, 10001, 0); err != ErrTooFar {
		t.Fatalf("want ErrTooFar, got %v", err)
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
		{StatusAccepted, StatusCancelled, ActorCustomer}, // kitchen started
		{StatusPlaced, StatusAccepted, ActorCustomer},
		{StatusPlaced, StatusDelivered, ActorRider},
		{StatusDelivered, StatusCancelled, ActorAdmin},
		{StatusPickedUp, StatusDelivered, ActorRestaurant},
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
