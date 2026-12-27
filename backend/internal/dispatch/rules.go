package dispatch

import "time"

// Rules control how offers go out and what a trip pays. Launch defaults for
// now; admin-managed settings per zone replace them (#20, #21).
type Rules struct {
	OfferTTL        time.Duration // how long a rider has to accept
	RidersPerRound  int           // how many riders see each round of offers
	RadiiM          []int         // search radius by round; the last one repeats
	BasePayoutPaise int64         // paid for every trip
	PerKmPaise      int64         // per km restaurant to customer
	MinPayoutPaise  int64
	MaxPayoutPaise  int64
}

// DefaultRules is the launch default: 5 riders at a time, 30 seconds to
// accept, widening from 3 km to 7 km.
func DefaultRules() Rules {
	return Rules{
		OfferTTL:        30 * time.Second,
		RidersPerRound:  5,
		RadiiM:          []int{3000, 5000, 7000},
		BasePayoutPaise: 2500,
		PerKmPaise:      600,
		MinPayoutPaise:  3000,
		MaxPayoutPaise:  12000,
	}
}

// Radius is the search radius for a round, counted from 1.
func (r Rules) Radius(round int) int {
	if round < 1 {
		round = 1
	}
	if round > len(r.RadiiM) {
		return r.RadiiM[len(r.RadiiM)-1]
	}
	return r.RadiiM[round-1]
}

// Payout is what the rider earns for a trip of tripM metres, rounded to the
// nearest rupee and kept within the min and max.
func (r Rules) Payout(tripM int) int64 {
	p := r.BasePayoutPaise + (r.PerKmPaise*int64(tripM)+500)/1000
	p = (p + 50) / 100 * 100
	if p < r.MinPayoutPaise {
		p = r.MinPayoutPaise
	}
	if p > r.MaxPayoutPaise {
		p = r.MaxPayoutPaise
	}
	return p
}
