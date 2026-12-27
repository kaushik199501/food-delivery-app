package ledger

import "testing"

func TestSplitItems(t *testing.T) {
	r := DefaultRules()
	for _, c := range []struct{ items, commission, gst, restaurant int64 }{
		{52000, 10400, 1872, 39728},
		{0, 0, 0, 0},
		{333, 67, 12, 254}, // half-up rounding on odd paise
	} {
		got := r.SplitItems(c.items)
		if got.CommissionPaise != c.commission || got.CommissionGSTPaise != c.gst || got.RestaurantPaise != c.restaurant {
			t.Errorf("SplitItems(%d) = %+v", c.items, got)
		}
		if got.CommissionPaise+got.CommissionGSTPaise+got.RestaurantPaise != c.items {
			t.Errorf("SplitItems(%d) loses money", c.items)
		}
	}
}
