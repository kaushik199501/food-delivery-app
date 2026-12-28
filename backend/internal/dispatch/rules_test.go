package dispatch

import "testing"

func TestPayout(t *testing.T) {
	r := DefaultRules()
	for _, c := range []struct {
		tripM int
		want  int64
	}{
		{0, 3000},      // minimum
		{2400, 3900},   // ₹25 + ₹14.40, rounded to the nearest rupee
		{5000, 5500},   // 25 + 30
		{30000, 12000}, // capped
	} {
		if got := r.Payout(c.tripM); got != c.want {
			t.Errorf("Payout(%d) = %d, want %d", c.tripM, got, c.want)
		}
	}
}

func TestRadius(t *testing.T) {
	r := DefaultRules()
	if r.Radius(1) != 3000 || r.Radius(2) != 5000 || r.Radius(3) != 7000 || r.Radius(9) != 7000 || r.Radius(0) != 3000 {
		t.Fatal("radius by round wrong")
	}
}
