package orders

import (
	"errors"
	"math"
)

// Pricing holds the fee rules. Defaults for now; issue #21 moves them into
// admin-managed settings per zone.
type Pricing struct {
	BaseDeliveryPaise  int64   // covers the first BaseDistanceKm
	BaseDistanceKm     float64 //
	PerKmPaise         int64   // after the base distance
	MaxDeliveryPaise   int64   // cap on the delivery fee
	PlatformFeePaise   int64   // flat, per order
	FoodGSTBasisPoints int64   // 5% on food, collected by the platform under GST section 9(5)
	FeesGSTBasisPoints int64   // 18% on delivery and platform fees
	MaxDistanceM       int     // beyond this we don't deliver (zones replace this in #17)
	MaxTipPaise        int64
	MaxItemsPerOrder   int
	MaxQuantityPerItem int
}

// DefaultPricing is the launch default.
func DefaultPricing() Pricing {
	return Pricing{
		BaseDeliveryPaise:  2500,
		BaseDistanceKm:     3,
		PerKmPaise:         800,
		MaxDeliveryPaise:   8000,
		PlatformFeePaise:   500,
		FoodGSTBasisPoints: 500,
		FeesGSTBasisPoints: 1800,
		MaxDistanceM:       10000,
		MaxTipPaise:        50000,
		MaxItemsPerOrder:   30,
		MaxQuantityPerItem: 20,
	}
}

// Bill is the price breakdown shown before and after placing an order.
type Bill struct {
	ItemsTotalPaise  int64 `json:"items_total_paise"`
	DeliveryFeePaise int64 `json:"delivery_fee_paise"`
	PlatformFeePaise int64 `json:"platform_fee_paise"`
	TaxPaise         int64 `json:"tax_paise"`
	TipPaise         int64 `json:"tip_paise"`
	DiscountPaise    int64 `json:"discount_paise"`
	TotalPaise       int64 `json:"total_paise"`
	DistanceM        int   `json:"distance_m"`
}

// ErrTooFar is returned when the address is outside the delivery radius.
var ErrTooFar = errors.New("orders: address too far from restaurant")

// Line is one priced cart line.
type Line struct {
	UnitPricePaise int64
	Quantity       int
}

// Compute prices a cart. All arithmetic is in integer paise.
func (p Pricing) Compute(lines []Line, distanceM int, tipPaise int64) (Bill, error) {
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

	tax := pct(items, p.FoodGSTBasisPoints) + pct(delivery+p.PlatformFeePaise, p.FeesGSTBasisPoints)
	b := Bill{
		ItemsTotalPaise:  items,
		DeliveryFeePaise: delivery,
		PlatformFeePaise: p.PlatformFeePaise,
		TaxPaise:         tax,
		TipPaise:         tipPaise,
		DistanceM:        distanceM,
	}
	b.TotalPaise = items + delivery + p.PlatformFeePaise + tax + tipPaise - b.DiscountPaise
	return b, nil
}

// pct applies basis points with half-up rounding to the nearest paisa.
func pct(amount, bp int64) int64 { return (amount*bp + 5000) / 10000 }

// DistanceM is the great-circle distance in metres. Road distance comes with
// MapmyIndia routing in #17; straight-line is close enough for fees in a city.
func DistanceM(lat1, lng1, lat2, lng2 float64) int {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return int(math.Round(2 * r * math.Asin(math.Sqrt(a))))
}
