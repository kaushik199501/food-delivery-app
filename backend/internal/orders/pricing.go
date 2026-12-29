package orders

import (
	"errors"
	"math"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// Pricing holds the fee rules. The fields with a JSON name are admin-managed
// settings (key "pricing" in orders.settings); the rest are fixed by law or
// by the app. Per-zone pricing comes with #17/#21.
type Pricing struct {
	BaseDeliveryPaise int64   `json:"base_delivery_paise"`     // covers the first BaseDistanceKm
	BaseDistanceKm    float64 `json:"base_distance_km"`        //
	PerKmPaise        int64   `json:"per_km_paise"`            // after the base distance
	MaxDeliveryPaise  int64   `json:"max_delivery_paise"`      // cap on the delivery fee
	PlatformFeePaise  int64   `json:"platform_fee_paise"`      // flat, per order
	MaxDistanceM      int     `json:"max_delivery_distance_m"` // beyond this we don't deliver, even inside a zone
	// Small-cart fee: charged when the item total is below SmallCartBelowPaise.
	SmallCartBelowPaise int64 `json:"small_cart_below_paise"`
	SmallCartFeePaise   int64 `json:"small_cart_fee_paise"`
	// Surge: an extra delivery charge an admin switches on in rain or rush
	// hours. SurgeReason is a code the apps translate: rain, demand, late_night.
	SurgeOn            bool   `json:"surge_on"`
	SurgeFeePaise      int64  `json:"surge_fee_paise"`
	SurgeReason        string `json:"surge_reason"`
	FoodGSTBasisPoints int64  `json:"-"` // 5% on food, collected by the platform under GST section 9(5)
	FeesGSTBasisPoints int64  `json:"-"` // 18% on delivery and platform fees
	MaxTipPaise        int64  `json:"-"`
	MaxItemsPerOrder   int    `json:"-"`
	MaxQuantityPerItem int    `json:"-"`
}

// Validate keeps admin edits within sane bounds.
func (p Pricing) Validate() error {
	switch {
	case p.BaseDeliveryPaise < 0 || p.BaseDeliveryPaise > 20000:
		return errors.New("base delivery fee must be between ₹0 and ₹200")
	case p.BaseDistanceKm < 0 || p.BaseDistanceKm > 20:
		return errors.New("base distance must be between 0 and 20 km")
	case p.PerKmPaise < 0 || p.PerKmPaise > 10000:
		return errors.New("per-km fee must be between ₹0 and ₹100")
	case p.MaxDeliveryPaise < p.BaseDeliveryPaise || p.MaxDeliveryPaise > 50000:
		return errors.New("delivery fee cap must be at least the base fee and at most ₹500")
	case p.PlatformFeePaise < 0 || p.PlatformFeePaise > 10000:
		return errors.New("platform fee must be between ₹0 and ₹100")
	case p.MaxDistanceM < 1000 || p.MaxDistanceM > 30000:
		return errors.New("delivery distance must be between 1 and 30 km")
	case p.SmallCartBelowPaise < 0 || p.SmallCartBelowPaise > 50000:
		return errors.New("small-cart limit must be between ₹0 and ₹500")
	case p.SmallCartFeePaise < 0 || p.SmallCartFeePaise > 5000:
		return errors.New("small-cart fee must be between ₹0 and ₹50")
	case p.SurgeFeePaise < 0 || p.SurgeFeePaise > 10000:
		return errors.New("surge fee must be between ₹0 and ₹100")
	case p.SurgeOn && !SurgeReasons[p.SurgeReason]:
		return errors.New("pick why the surge fee is on: rain, demand or late_night")
	}
	return nil
}

// SurgeReasons are the reasons the customer can be shown for a surge fee.
var SurgeReasons = map[string]bool{"rain": true, "demand": true, "late_night": true}

// DefaultPricing is the launch default.
func DefaultPricing() Pricing {
	return Pricing{
		BaseDeliveryPaise:   2500,
		BaseDistanceKm:      3,
		PerKmPaise:          800,
		MaxDeliveryPaise:    8000,
		PlatformFeePaise:    500,
		FoodGSTBasisPoints:  500,
		FeesGSTBasisPoints:  1800,
		MaxDistanceM:        10000,
		SmallCartBelowPaise: 14900,
		SmallCartFeePaise:   1500,
		SurgeFeePaise:       2000,
		SurgeReason:         "rain",
		MaxTipPaise:         50000,
		MaxItemsPerOrder:    30,
		MaxQuantityPerItem:  20,
	}
}

// Bill is the price breakdown shown before and after placing an order.
//
// total = items + delivery + platform + small cart + surge + tax + tip - discount.
// Tax is food GST (on items after a food discount) plus GST on fees.
type Bill struct {
	ItemsTotalPaise   int64 `json:"items_total_paise"`
	DeliveryFeePaise  int64 `json:"delivery_fee_paise"`
	PlatformFeePaise  int64 `json:"platform_fee_paise"`
	SmallCartFeePaise int64 `json:"small_cart_fee_paise"`
	// How much more food would drop the small-cart fee (0 when there is none).
	SmallCartGapPaise int64  `json:"small_cart_gap_paise"`
	SurgeFeePaise     int64  `json:"surge_fee_paise"`
	SurgeReason       string `json:"surge_reason,omitempty"`
	TaxPaise          int64  `json:"tax_paise"`
	FoodTaxPaise      int64  `json:"food_tax_paise"`
	TipPaise          int64  `json:"tip_paise"`
	DiscountPaise     int64  `json:"discount_paise"`
	// The part of the discount the restaurant pays for.
	RestaurantDiscountPaise int64 `json:"restaurant_discount_paise"`
	// The part of the discount the customer's membership gave (#40).
	MemberSavingPaise int64 `json:"member_saving_paise"`
	// The part of the discount that is off the delivery fee; the rest is off the food.
	DeliveryDiscountPaise int64  `json:"delivery_discount_paise"`
	CouponCode            string `json:"coupon_code,omitempty"`
	TotalPaise            int64  `json:"total_paise"`
	DistanceM             int    `json:"distance_m"`
}

// ErrTooFar is returned when the address is outside the delivery radius.
var ErrTooFar = errors.New("orders: address too far from restaurant")

// Line is one priced cart line.
type Line struct {
	UnitPricePaise int64
	Quantity       int
}

// Discount is a coupon already checked against the cart (see coupons.go).
type Discount struct {
	Code       string
	Kind       string // percent, flat, free_delivery
	Value      int64  // basis points for percent, paise for flat
	MaxPaise   int64  // cap; 0 = none
	Restaurant bool   // the restaurant pays for it
}

// Benefits are what a membership gives on each order (#40).
type Benefits struct {
	FreeDelivery         bool  `json:"free_delivery"`
	FreeDeliveryMinPaise int64 `json:"free_delivery_min_paise"` // food total it starts from
	DiscountBps          int64 `json:"discount_bps"`            // off the food; 0 = none
	DiscountMaxPaise     int64 `json:"discount_max_paise"`      // 0 = no cap
	DiscountMinPaise     int64 `json:"discount_min_paise"`      // food total it starts from
}

// foodOff is the member discount on this much food.
func (m Benefits) foodOff(items int64) int64 {
	if items < m.DiscountMinPaise {
		return 0
	}
	off := pct(items, m.DiscountBps)
	if m.DiscountMaxPaise > 0 {
		off = min(off, m.DiscountMaxPaise)
	}
	return min(off, items)
}

// Compute prices a cart. All arithmetic is in integer paise. m is the
// customer's membership (nil for none). A coupon and the member discount
// never add up on the food: the customer gets the bigger one, and when the
// coupon wouldn't save anything on top it is left out (CouponCode is empty).
func (p Pricing) Compute(lines []Line, distanceM int, tipPaise int64, d *Discount, m *Benefits) (Bill, error) {
	if distanceM > p.MaxDistanceM {
		return Bill{}, ErrTooFar
	}
	var items int64
	for _, l := range lines {
		items += l.UnitPricePaise * int64(l.Quantity)
	}
	delivery := p.BaseDeliveryPaise
	if km := float64(distanceM) / 1000; km > p.BaseDistanceKm {
		delivery += int64(math.Ceil(km-p.BaseDistanceKm)) * p.PerKmPaise
	}
	delivery = min(delivery, p.MaxDeliveryPaise)
	b := Bill{
		ItemsTotalPaise:  items,
		DeliveryFeePaise: delivery,
		PlatformFeePaise: p.PlatformFeePaise,
		TipPaise:         tipPaise,
		DistanceM:        distanceM,
	}
	if items < p.SmallCartBelowPaise && p.SmallCartFeePaise > 0 {
		b.SmallCartFeePaise = p.SmallCartFeePaise
		b.SmallCartGapPaise = p.SmallCartBelowPaise - items
	}
	if p.SurgeOn && p.SurgeFeePaise > 0 {
		b.SurgeFeePaise, b.SurgeReason = p.SurgeFeePaise, p.SurgeReason
	}

	var foodOff, deliveryOff int64
	if m != nil {
		foodOff = m.foodOff(items)
		if m.FreeDelivery && items >= m.FreeDeliveryMinPaise {
			deliveryOff = delivery
		}
		b.MemberSavingPaise = foodOff + deliveryOff
	}
	if d != nil {
		var off int64
		switch d.Kind {
		case "percent":
			off = pct(items, d.Value)
		case "flat":
			off = d.Value
		}
		if d.MaxPaise > 0 {
			off = min(off, d.MaxPaise)
		}
		off = min(off, items)
		switch {
		case d.Kind == "free_delivery" && deliveryOff == 0:
			deliveryOff, b.CouponCode = delivery, d.Code
		case d.Kind != "free_delivery" && (off > foodOff || m == nil):
			b.MemberSavingPaise -= foodOff
			foodOff, b.CouponCode = off, d.Code
			if d.Restaurant {
				b.RestaurantDiscountPaise = off
			}
		}
	}
	b.DiscountPaise, b.DeliveryDiscountPaise = foodOff+deliveryOff, deliveryOff
	// GST is on what is actually charged, so it follows the discount.
	b.FoodTaxPaise = pct(items-foodOff, p.FoodGSTBasisPoints)
	b.TaxPaise = b.FoodTaxPaise + pct(delivery-deliveryOff+p.PlatformFeePaise+b.SmallCartFeePaise+b.SurgeFeePaise, p.FeesGSTBasisPoints)
	b.TotalPaise = items + delivery + p.PlatformFeePaise + b.SmallCartFeePaise + b.SurgeFeePaise + b.TaxPaise + tipPaise - b.DiscountPaise
	return b, nil
}

// pct applies basis points with half-up rounding to the nearest paisa.
func pct(amount, bp int64) int64 { return (amount*bp + 5000) / 10000 }

// DistanceM is the great-circle distance in metres. Road distance comes with
// MapmyIndia routing in #17; straight-line is close enough for fees in a city.
func DistanceM(lat1, lng1, lat2, lng2 float64) int { return geo.DistanceM(lat1, lng1, lat2, lng2) }

// withZoneFee adds a zone's incident fee (#30) to the surge fee, so the
// customer sees one "surge" line with its reason and the ledger books it the
// same way. Rain stays rain; any other zone trouble shows as high demand.
func withZoneFee(p Pricing, feePaise int64, reason string) Pricing {
	if feePaise <= 0 {
		return p
	}
	if !p.SurgeOn {
		p.SurgeFeePaise, p.SurgeOn = 0, true
		p.SurgeReason = "demand"
		if reason == "rain" {
			p.SurgeReason = "rain"
		}
	}
	p.SurgeFeePaise += feePaise
	return p
}
