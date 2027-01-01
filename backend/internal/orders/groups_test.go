package orders

import (
	"testing"

	"github.com/google/uuid"
)

func TestSplitBill(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	line := func(id uuid.UUID, name string, price int64, n int) QuoteLine {
		return QuoteLine{UnitPricePaise: price, Quantity: n, ForName: name, memberID: id}
	}
	lines := []QuoteLine{line(a, "Asha", 10000, 1), line(b, "Rahul", 10000, 1), line(c, "Asha", 5000, 2)}
	for _, total := range []int64{30000, 33333, 25001, 1} {
		got := splitBill(lines, total)
		if len(got) != 3 {
			t.Fatalf("two people called Asha are two shares, got %+v", got)
		}
		var sum int64
		for _, s := range got {
			sum += s.SharePaise
			if d := s.SharePaise - total/3; d < -1 || d > 1 {
				t.Errorf("total %d: equal dishes should give equal shares, got %+v", total, got)
			}
		}
		if sum != total {
			t.Errorf("shares add up to %d, want %d", sum, total)
		}
	}
	if got := splitBill([]QuoteLine{{UnitPricePaise: 100, Quantity: 1}}, 100); got != nil {
		t.Errorf("an ordinary order has no split, got %+v", got)
	}
}
