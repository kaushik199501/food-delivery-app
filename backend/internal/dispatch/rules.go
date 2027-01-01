package dispatch

import (
	"errors"
	"time"
)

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
	SurgeSharePct   int // of the customer's surge fee, paid to the rider (#50)
	// Two orders on one trip (#49).
	Batching       bool
	BatchBasePaise int64 // paid for the added order, plus PerKmPaise for the extra distance
	BatchMaxExtraM int   // how much longer the trip may get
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
		SurgeSharePct:   80,
		Batching:        true,
		BatchBasePaise:  1500,
		BatchMaxExtraM:  2500,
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

// AddedPayout is what a second order adds to a trip that gets extraM metres
// longer: never more than the order pays alone.
func (r Rules) AddedPayout(extraM int, alone int64) int64 {
	p := r.BatchBasePaise + (r.PerKmPaise*int64(extraM)+500)/1000
	return min((p+50)/100*100, alone)
}

// Settings are the parts of Rules an admin can change (key "dispatch" in
// dispatch.settings). Search radii stay in code until zones arrive (#17).
type Settings struct {
	OfferTTLSeconds int   `json:"offer_ttl_seconds"`
	RidersPerRound  int   `json:"riders_per_round"`
	BasePayoutPaise int64 `json:"base_payout_paise"`
	PerKmPaise      int64 `json:"per_km_paise"`
	MinPayoutPaise  int64 `json:"min_payout_paise"`
	MaxPayoutPaise  int64 `json:"max_payout_paise"`
	SurgeSharePct   int   `json:"surge_share_pct"`
	Batching        bool  `json:"batching"`
	BatchBasePaise  int64 `json:"batch_base_paise"`
	BatchMaxExtraM  int   `json:"batch_max_extra_m"`
}

// SettingsOf returns the admin-managed part of r.
func SettingsOf(r Rules) Settings {
	return Settings{
		OfferTTLSeconds: int(r.OfferTTL / time.Second), RidersPerRound: r.RidersPerRound,
		BasePayoutPaise: r.BasePayoutPaise, PerKmPaise: r.PerKmPaise,
		MinPayoutPaise: r.MinPayoutPaise, MaxPayoutPaise: r.MaxPayoutPaise,
		SurgeSharePct: r.SurgeSharePct, Batching: r.Batching, BatchBasePaise: r.BatchBasePaise, BatchMaxExtraM: r.BatchMaxExtraM,
	}
}

// Apply returns r with the admin's values.
func (s Settings) Apply(r Rules) Rules {
	r.OfferTTL = time.Duration(s.OfferTTLSeconds) * time.Second
	r.RidersPerRound = s.RidersPerRound
	r.BasePayoutPaise, r.PerKmPaise = s.BasePayoutPaise, s.PerKmPaise
	r.MinPayoutPaise, r.MaxPayoutPaise = s.MinPayoutPaise, s.MaxPayoutPaise
	r.SurgeSharePct = s.SurgeSharePct
	r.Batching, r.BatchBasePaise, r.BatchMaxExtraM = s.Batching, s.BatchBasePaise, s.BatchMaxExtraM
	return r
}

// Validate keeps admin edits within sane bounds.
func (s Settings) Validate() error {
	switch {
	case s.OfferTTLSeconds < 10 || s.OfferTTLSeconds > 120:
		return errors.New("offer time must be between 10 and 120 seconds")
	case s.RidersPerRound < 1 || s.RidersPerRound > 20:
		return errors.New("riders per round must be between 1 and 20")
	case s.BasePayoutPaise < 0 || s.PerKmPaise < 0:
		return errors.New("payouts must not be negative")
	case s.MinPayoutPaise < 0 || s.MaxPayoutPaise < s.MinPayoutPaise || s.MaxPayoutPaise > 100000:
		return errors.New("maximum payout must be at least the minimum and at most ₹1000")
	case s.SurgeSharePct < 0 || s.SurgeSharePct > 100:
		return errors.New("the rider's share of the surge fee must be 0 to 100%")
	case s.BatchBasePaise < 0 || s.BatchBasePaise > s.MaxPayoutPaise:
		return errors.New("pay for an added order must be between ₹0 and the maximum trip pay")
	case s.BatchMaxExtraM < 0 || s.BatchMaxExtraM > 10000:
		return errors.New("extra distance for an added order must be between 0 and 10 km")
	}
	return nil
}
