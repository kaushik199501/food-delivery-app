package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// CatalogLine is one cart line priced by the catalog, with the size and
// add-ons the customer chose.
type CatalogLine struct {
	ItemID         uuid.UUID   `json:"item_id"`
	Name           string      `json:"name"`
	Options        string      `json:"options"`
	UnitPricePaise int64       `json:"unit_price_paise"`
	IsVeg          bool        `json:"is_veg"`
	VariantID      *uuid.UUID  `json:"variant_id"`
	AddonIDs       []uuid.UUID `json:"addon_ids"`
	// "", "unavailable" (gone, out of stock, not served now) or "options".
	Problem string `json:"problem"`
}

// CatalogRestaurant is the part of a restaurant an order needs.
type CatalogRestaurant struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	Lat               float64   `json:"lat"`
	Lng               float64   `json:"lng"`
	IsAcceptingOrders bool      `json:"is_accepting_orders"`
	// The customer can collect at the counter (#36).
	OffersPickup    bool  `json:"offers_pickup"`
	PrepTimeMinutes int32 `json:"prep_time_minutes"`
	// Extra minutes while the kitchen is in busy mode (0 otherwise).
	BusyMinutes int32 `json:"busy_minutes"`
}

// PriceCheck is the catalog's answer for one cart.
type PriceCheck struct {
	Restaurant     CatalogRestaurant `json:"restaurant"`
	Lines          []CatalogLine     `json:"lines"`
	Serviceability *Serviceability   `json:"serviceability"`
}

// Serviceability is whether the restaurant can deliver to the address now.
type Serviceability struct {
	OpenNow bool       `json:"open_now"`
	OpensAt *time.Time `json:"opens_at"`
	Zone    struct {
		ID     *uuid.UUID `json:"id"`     // nil when zones are not set up
		Status string     `json:"status"` // ok, outside, paused
		Name   string     `json:"name"`
		Reason string     `json:"reason"`
		// Rain, high demand…: minutes added to every delivery in the zone.
		DelayMinutes int    `json:"delay_minutes"`
		DelayReason  string `json:"delay_reason"`
		// An incident fee ops switched on for the zone (#30), added to the surge fee.
		ExtraFeePaise int64 `json:"extra_fee_paise"`
	} `json:"zone"`
	SameZone bool `json:"same_zone"`
}

// Destination is where and when an order should reach the customer.
type Destination struct {
	geo.Point
	Pickup bool       // collected at the counter; Point is ignored
	At     *time.Time // start of the chosen slot; nil = as soon as possible
}

// Catalog prices carts. Orders never trust prices sent by the app.
type Catalog interface {
	PriceCheck(ctx context.Context, restaurantID uuid.UUID, lines []CartLine, to Destination) (*PriceCheck, error)
	// Peers are the restaurants around one, for the anonymous comparison (#47).
	Peers(ctx context.Context, restaurantID uuid.UUID) ([]Peer, error)
}

// Peer is a restaurant near another one.
type Peer struct {
	ID          uuid.UUID `json:"id"`
	DistanceM   float64   `json:"distance_m"`
	Alike       bool      `json:"alike"` // shares a cuisine and costs about the same
	Rating      float64   `json:"rating"`
	RatingCount int       `json:"rating_count"`
}

// ErrRestaurantNotFound means the catalog has no such restaurant.
var ErrRestaurantNotFound = errors.New("orders: restaurant not found")

// HTTPCatalog calls the catalog service's internal price-check endpoint.
type HTTPCatalog struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (c *HTTPCatalog) PriceCheck(ctx context.Context, restaurantID uuid.UUID, lines []CartLine, to Destination) (*PriceCheck, error) {
	type choice struct {
		ItemID    uuid.UUID   `json:"item_id"`
		VariantID *uuid.UUID  `json:"variant_id,omitempty"`
		AddonIDs  []uuid.UUID `json:"addon_ids,omitempty"`
	}
	cs := make([]choice, len(lines))
	for i, l := range lines {
		cs[i] = choice{ItemID: l.ItemID, VariantID: l.VariantID, AddonIDs: l.AddonIDs}
	}
	in := map[string]any{"restaurant_id": restaurantID, "lines": cs}
	if to.Pickup {
		in["pickup"] = true
	} else {
		in["deliver_to"] = to.Point
	}
	if to.At != nil {
		in["at"] = to.At
	}
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/price-check", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("catalog price check: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrRestaurantNotFound
	default:
		return nil, fmt.Errorf("catalog price check: status %d", res.StatusCode)
	}
	var pc PriceCheck
	if err := json.NewDecoder(res.Body).Decode(&pc); err != nil {
		return nil, err
	}
	return &pc, nil
}

func (c *HTTPCatalog) Peers(ctx context.Context, restaurantID uuid.UUID) ([]Peer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/internal/v1/restaurants/"+restaurantID.String()+"/peers", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("catalog peers: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog peers: status %d", res.StatusCode)
	}
	var out struct {
		Peers []Peer `json:"peers"`
	}
	return out.Peers, json.NewDecoder(res.Body).Decode(&out)
}
