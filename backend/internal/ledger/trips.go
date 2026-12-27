package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// HTTPTrips reads trip pay from the dispatch service's internal API.
type HTTPTrips struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (c *HTTPTrips) Payout(ctx context.Context, orderID uuid.UUID) (uuid.UUID, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/internal/v1/trips/"+orderID.String(), nil)
	if err != nil {
		return uuid.Nil, 0, err
	}
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return uuid.Nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		// Dispatch has no trip for this order: retrying won't change that, so
		// the event is parked in ledger.rejected_events for a person to look at.
		return uuid.Nil, 0, fmt.Errorf("dispatch has no trip for this order: %w", ErrNoRider)
	}
	if res.StatusCode != http.StatusOK {
		return uuid.Nil, 0, fmt.Errorf("dispatch trip: status %d", res.StatusCode)
	}
	var t struct {
		RiderID     uuid.UUID `json:"rider_id"`
		PayoutPaise int64     `json:"payout_paise"`
	}
	if err := json.NewDecoder(res.Body).Decode(&t); err != nil {
		return uuid.Nil, 0, err
	}
	return t.RiderID, t.PayoutPaise, nil
}
