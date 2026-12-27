package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// HTTPOrders calls the order service's internal assign endpoint.
type HTTPOrders struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (c *HTTPOrders) Assign(ctx context.Context, orderID, riderID uuid.UUID) error {
	body, _ := json.Marshal(map[string]any{"rider_id": riderID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/orders/"+orderID.String()+"/assign", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("orders assign: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusOK {
		return nil
	}
	if res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusNotFound {
		// The order was cancelled or moved on while the rider was accepting.
		return errOfferGone
	}
	return fmt.Errorf("orders assign: status %d", res.StatusCode)
}
