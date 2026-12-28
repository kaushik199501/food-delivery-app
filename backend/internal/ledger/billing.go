package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Billing is a restaurant's settlement details from catalog: names and tax ids
// for the invoice, the bank account the payout goes to, and the commission
// agreed at sign-up (nil: the platform default).
type Billing struct {
	RestaurantID  uuid.UUID `json:"restaurant_id"`
	Name          string    `json:"name"`
	LegalName     string    `json:"legal_name"`
	Address       string    `json:"address"`
	GSTIN         string    `json:"gstin"`
	HasPAN        bool      `json:"has_pan"`
	FSSAI         string    `json:"fssai_number"`
	BankHolder    string    `json:"bank_holder_name"`
	BankLast4     string    `json:"bank_account_last4"`
	BankIFSC      string    `json:"bank_ifsc"`
	CommissionBPS *int32    `json:"commission_bps,omitempty"`
}

// Restaurants looks up billing details for many restaurants at once.
type Restaurants interface {
	Billing(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error)
}

// HTTPRestaurants reads billing details from catalog's internal API. Details
// rarely change, so each restaurant is cached for TTL (default 10 minutes).
type HTTPRestaurants struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
	TTL         time.Duration

	mu    sync.Mutex
	cache map[uuid.UUID]cachedBilling
}

type cachedBilling struct {
	b  Billing
	at time.Time
}

func (c *HTTPRestaurants) Billing(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error) {
	ttl := c.TTL
	if ttl == 0 {
		ttl = 10 * time.Minute
	}
	out := make(map[uuid.UUID]Billing, len(ids))
	var missing []uuid.UUID
	c.mu.Lock()
	for _, id := range ids {
		if v, ok := c.cache[id]; ok && time.Since(v.at) < ttl {
			out[id] = v.b
		} else {
			missing = append(missing, id)
		}
	}
	c.mu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	body, _ := json.Marshal(map[string]any{"ids": missing})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/restaurants/billing", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog billing: status %d", res.StatusCode)
	}
	var got struct {
		Restaurants []Billing `json:"restaurants"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, err
	}
	now := time.Now()
	c.mu.Lock()
	if c.cache == nil {
		c.cache = map[uuid.UUID]cachedBilling{}
	}
	for _, b := range got.Restaurants {
		out[b.RestaurantID] = b
		c.cache[b.RestaurantID] = cachedBilling{b, now}
	}
	c.mu.Unlock()
	return out, nil
}
