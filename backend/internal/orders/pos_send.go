package orders

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
)

// Sending orders to tills (#48). Rows are written in the transaction that
// changes the order, so none is lost, and sent from here with retries. They
// are signed the Standard Webhooks way (standardwebhooks.com), so tills can
// check them with a ready-made library.

// posRetries is the wait after each failed try; after the last it is given up.
var posRetries = []time.Duration{
	10 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
}

const posTimeout = 10 * time.Second

// queuePos notes an order change for the outlet's till, if it has one.
func queuePos(ctx context.Context, q *ordersdb.Queries, o ordersdb.OrdersOrder) error {
	event := "order.updated"
	switch o.Status {
	case StatusAwaitingPayment, StatusScheduled:
		return nil // not the kitchen's yet
	case StatusPlaced:
		event = "order.placed"
	case StatusAccepted:
		if o.PartyID.Valid {
			event = "order.placed" // a party reaches the kitchen already accepted (#43)
		}
	}
	return q.QueuePosEvent(ctx, ordersdb.QueuePosEventParams{OrderID: o.ID, Event: event, OrderStatus: o.Status, RestaurantID: o.RestaurantID})
}

// RunPosWebhooks sends what is due until ctx ends.
func (s *Service) RunPosWebhooks(ctx context.Context) {
	client := posClient(s.posLocal)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var cleaned time.Time
	for {
		n, err := s.sendPosBatch(ctx, client)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("orders: till webhooks", "err", err)
		}
		if time.Since(cleaned) > 24*time.Hour {
			if _, err := s.q.DeleteOldPosDeliveries(ctx); err == nil {
				cleaned = time.Now()
			}
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) sendPosBatch(ctx context.Context, client *http.Client) (int, error) {
	due, err := s.q.ClaimPosDeliveries(ctx, 50)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, d := range due {
		wg.Go(func() { s.sendPos(ctx, client, d) })
	}
	wg.Wait()
	return len(due), nil
}

func (s *Service) sendPos(ctx context.Context, client *http.Client, d ordersdb.ClaimPosDeliveriesRow) {
	code, err := s.postPos(ctx, client, d)
	if ctx.Err() != nil {
		return // shutting down; it is taken up again in two minutes
	}
	p := ordersdb.FinishPosDeliveryParams{ID: d.ID, Ok: err == nil}
	if code > 0 {
		p.ResponseCode = pgtype.Int4{Int32: int32(code), Valid: true}
	}
	if err != nil {
		p.Error = err.Error()
		if d.Event != "test" && int(d.Attempts) <= len(posRetries) {
			next := time.Now().Add(posRetries[d.Attempts-1])
			p.NextAt = &next
		}
	}
	if err := s.q.FinishPosDelivery(ctx, p); err != nil {
		s.log.Warn("orders: till webhook result", "delivery", d.ID, "err", err)
	}
}

// postPos sends one message. The error is a short code for the owner's page.
func (s *Service) postPos(ctx context.Context, client *http.Client, d ordersdb.ClaimPosDeliveriesRow) (int, error) {
	msg := map[string]any{"type": d.Event, "timestamp": d.CreatedAt.UTC().Format(time.RFC3339), "restaurant_id": d.RestaurantID}
	if d.OrderID.Valid {
		v, err := s.view(ctx, d.OrderID.UUID, ActorRestaurant)
		if err != nil {
			return 0, errors.New("internal")
		}
		msg["data"] = s.posOrders(ctx, d.RestaurantID, []OrderView{*v})[0]
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return 0, errors.New("internal")
	}
	ctx, cancel := context.WithTimeout(ctx, posTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Url, strings.NewReader(string(body)))
	if err != nil {
		return 0, errors.New("address")
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "FoodDelivery-Webhook/1")
	req.Header.Set("webhook-id", d.ID.String())
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", signPos(s.posSecret(d.RestaurantID, d.SecretVersion), d.ID, ts, body))
	res, err := client.Do(req)
	if err != nil {
		var dns *net.DNSError
		var ne net.Error
		switch {
		case errors.Is(err, errPrivateAddress), errors.As(err, &dns):
			return 0, errors.New("address")
		case errors.As(err, &ne) && ne.Timeout():
			return 0, errors.New("timeout")
		}
		return 0, errors.New("connection")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, errors.New("response")
	}
	return res.StatusCode, nil
}

func signPos(secret string, id uuid.UUID, ts string, body []byte) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "%s.%s.%s", id, ts, body)
	return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
}

var errPrivateAddress = errors.New("orders: address isn't on the public internet")

// posClient posts only to the public internet: an owner chooses the address,
// so it must not reach our own network. The check is on the address actually
// dialled, after DNS. Redirects aren't followed.
func posClient(local bool) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || (!local && !publicIP(ap.Addr())) {
			return errPrivateAddress
		}
		return nil
	}}
	return &http.Client{
		Timeout:       posTimeout,
		Transport:     &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var notPublic = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

func publicIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// PosCodes implements PosCatalog.
func (c *HTTPCatalog) PosCodes(ctx context.Context, restaurant uuid.UUID) (map[uuid.UUID]string, error) {
	status, b, err := c.PosForward(ctx, http.MethodGet, restaurant, "menu", nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("catalog pos: status %d", status)
	}
	var menu struct {
		Categories []struct {
			Items []struct {
				ItemID uuid.UUID `json:"item_id"`
				Code   *string   `json:"code"`
			} `json:"items"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(b, &menu); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	for _, c := range menu.Categories {
		for _, i := range c.Items {
			if i.Code != nil {
				out[i.ItemID] = *i.Code
			}
		}
	}
	return out, nil
}

func readAll(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("orders: answer too large")
	}
	return b, err
}
