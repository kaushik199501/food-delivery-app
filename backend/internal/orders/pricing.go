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
	BaseDeliveryPaise  int64   `json:"base_delivery_paise"`     // covers the first BaseDistanceKm
	BaseDistanceKm     float64 `json:"base_distance_km"`        //
	PerKmPaise         int64   `json:"per_km_paise"`            // after the base distance
	MaxDeliveryPaise   int64   `json:"max_delivery_paise"`      // cap on the delivery fee
	PlatformFeePaise   int64   `json:"platform_fee_paise"`      // flat, per order
	MaxDistanceM       int     `json:"max_delivery_distance_m"` // beyond this we don't deliver (zones replace this in #17)
	FoodGSTBasisPoints int64   `json:"-"`                       // 5% on food, collected by the platform under GST section 9(5)
	FeesGSTBasisPoints int64   `json:"-"`                       // 18% on delivery and platform fees
	MaxTipPaise        int64   `json:"-"`
	MaxItemsPerOrder   int     `json:"-"`
	MaxQuantityPerItem int     `json:"-"`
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
	}
	return nil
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
func DistanceM(lat1, lng1, lat2, lng2 float64) int { return geo.DistanceM(lat1, lng1, lat2, lng2) }
