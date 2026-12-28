package realtime

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// HTTPOrderAccess asks the order service whether the token may read the
// order: if GET /v1/orders/{id} succeeds with the user's own token, they
// may follow it. The order service stays the one place that decides.
type HTTPOrderAccess struct {
	OrdersURL string
	Client    *http.Client
}

func (a *HTTPOrderAccess) CanWatch(ctx context.Context, token string, orderID uuid.UUID) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.OrdersURL+"/v1/orders/"+orderID.String(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	hc := a.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	switch res.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusForbidden, http.StatusNotFound, http.StatusUnauthorized:
		return false, nil
	}
	return false, fmt.Errorf("orders: status %d", res.StatusCode)
}
