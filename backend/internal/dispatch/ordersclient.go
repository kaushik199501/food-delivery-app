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

// HTTPOrders calls the order service's internal endpoints.
type HTTPOrders struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (c *HTTPOrders) post(ctx context.Context, path string, v any) (int, error) {
	body, _ := json.Marshal(v)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	return res.StatusCode, nil
}

func (c *HTTPOrders) Assign(ctx context.Context, orderID, riderID uuid.UUID) error {
	code, err := c.post(ctx, "/internal/v1/orders/"+orderID.String()+"/assign", map[string]any{"rider_id": riderID})
	if err != nil {
		return fmt.Errorf("orders assign: %w", err)
	}
	switch code {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusConflict, http.StatusNotFound:
		// The order was cancelled or moved on while the rider was accepting.
		return errOfferGone
	}
	return fmt.Errorf("orders assign: status %d", code)
}

// Undeliverable asks orders to close a picked-up order the customer never
// came to the door for.
func (c *HTTPOrders) Undeliverable(ctx context.Context, orderID, riderID uuid.UUID) error {
	code, err := c.post(ctx, "/internal/v1/orders/"+orderID.String()+"/undeliverable", map[string]any{"rider_id": riderID})
	if err != nil {
		return fmt.Errorf("orders undeliverable: %w", err)
	}
	switch code {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusConflict, http.StatusNotFound:
		return errTripOver
	}
	return fmt.Errorf("orders undeliverable: status %d", code)
}

// Unassign asks orders to take a trip back from its rider (ops reassigns it).
func (c *HTTPOrders) Unassign(ctx context.Context, orderID, riderID uuid.UUID, note string) error {
	code, err := c.post(ctx, "/internal/v1/orders/"+orderID.String()+"/unassign", map[string]any{"rider_id": riderID, "note": note})
	if err != nil {
		return fmt.Errorf("orders unassign: %w", err)
	}
	switch code {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusConflict, http.StatusNotFound:
		return newErr(http.StatusConflict, "not_assigned", "the order moved on; refresh and try again")
	}
	return fmt.Errorf("orders unassign: status %d", code)
}
