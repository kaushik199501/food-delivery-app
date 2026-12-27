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
)

// CatalogItem is a menu item as the catalog prices it right now.
type CatalogItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	PricePaise  int64     `json:"price_paise"`
	IsVeg       bool      `json:"is_veg"`
	IsAvailable bool      `json:"is_available"`
}

// CatalogRestaurant is the part of a restaurant an order needs.
type CatalogRestaurant struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	Lat               float64   `json:"lat"`
	Lng               float64   `json:"lng"`
	IsAcceptingOrders bool      `json:"is_accepting_orders"`
	PrepTimeMinutes   int32     `json:"prep_time_minutes"`
}

// PriceCheck is the catalog's answer for one cart.
type PriceCheck struct {
	Restaurant CatalogRestaurant `json:"restaurant"`
	Items      []CatalogItem     `json:"items"`
}

// Catalog prices carts. Orders never trust prices sent by the app.
type Catalog interface {
	PriceCheck(ctx context.Context, restaurantID uuid.UUID, itemIDs []uuid.UUID) (*PriceCheck, error)
}

// ErrRestaurantNotFound means the catalog has no such restaurant.
var ErrRestaurantNotFound = errors.New("orders: restaurant not found")

// HTTPCatalog calls the catalog service's internal price-check endpoint.
type HTTPCatalog struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (c *HTTPCatalog) PriceCheck(ctx context.Context, restaurantID uuid.UUID, itemIDs []uuid.UUID) (*PriceCheck, error) {
	body, _ := json.Marshal(map[string]any{"restaurant_id": restaurantID, "item_ids": itemIDs})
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
