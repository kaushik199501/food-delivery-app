package catalog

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

// HTTPIdentity calls the identity service's internal API.
type HTTPIdentity struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

// GrantOwner makes userID the owner of restaurantID.
func (c *HTTPIdentity) GrantOwner(ctx context.Context, userID, restaurantID uuid.UUID) error {
	body, _ := json.Marshal(map[string]string{"restaurant_id": restaurantID.String()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/users/"+userID.String()+"/grant-owner", bytes.NewReader(body))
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
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("identity grant-owner: HTTP %d", res.StatusCode)
	}
	return nil
}
