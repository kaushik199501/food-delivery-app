package orders

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// POS integration (#48). A restaurant's till uses the partner API (/v1/pos/*)
// with a key made for one outlet, and gets orders pushed to a web address.
// The rules for an order are the dashboard's: the till is one more member of
// the kitchen. Menu and stock are passed on to the catalog.

const (
	posKeyStart   = "fdpos_"
	maxPosKeys    = 5
	posPerMinute  = 120
	maxPosBody    = 2 << 20
	posCodesFresh = time.Minute
)

// PosKey is a key as its owner sees it; the key itself is shown once.
type PosKey struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// PosWebhook is where orders are sent, with the secret that signs them.
type PosWebhook struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

// PosDelivery is one message to the till and how it went.
type PosDelivery struct {
	ID           uuid.UUID  `json:"id"`
	Event        string     `json:"event"`
	OrderCode    string     `json:"order_code"`
	OrderStatus  string     `json:"order_status"`
	CreatedAt    time.Time  `json:"created_at"`
	DeliveredAt  *time.Time `json:"delivered_at"`
	NextAt       *time.Time `json:"next_at"` // null: delivered or given up
	Attempts     int        `json:"attempts"`
	ResponseCode *int32     `json:"response_code"`
	Error        string     `json:"error"`
}

// PosSetup is the owner's page.
type PosSetup struct {
	Keys       []PosKey      `json:"keys"`
	Webhook    *PosWebhook   `json:"webhook"`
	Deliveries []PosDelivery `json:"deliveries"` // last 20, newest first
}

func ownsOutlet(c *auth.Claims, id uuid.UUID) error {
	if !c.HasScoped(auth.RoleRestaurantOwner, id) {
		return errForbidden
	}
	return nil
}

func posKeyView(k ordersdb.OrdersPosKey) PosKey {
	return PosKey{ID: k.ID, Name: k.Name, Hint: k.Hint, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}
}

// posSecret is the outlet's signing secret, in the Standard Webhooks form.
func (s *Service) posSecret(restaurant uuid.UUID, version int32) string {
	m := hmac.New(sha256.New, s.giftSecret)
	fmt.Fprintf(m, "pos webhook v1 %s %d", restaurant, version)
	return "whsec_" + base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// PosSetupFor is the page's data. Owners only: a key can change prices.
func (s *Service) PosSetupFor(ctx context.Context, c *auth.Claims, id uuid.UUID) (*PosSetup, error) {
	if err := ownsOutlet(c, id); err != nil {
		return nil, err
	}
	keys, err := s.q.ListPosKeys(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &PosSetup{Keys: make([]PosKey, 0, len(keys)), Deliveries: []PosDelivery{}}
	for _, k := range keys {
		out.Keys = append(out.Keys, posKeyView(k))
	}
	w, err := s.q.GetPosWebhook(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Webhook = &PosWebhook{URL: w.Url, Secret: s.posSecret(id, w.SecretVersion)}
	rows, err := s.q.ListPosDeliveries(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, d := range rows {
		v := PosDelivery{ID: d.ID, Event: d.Event, OrderCode: d.OrderCode, OrderStatus: d.OrderStatus, CreatedAt: d.CreatedAt, DeliveredAt: d.DeliveredAt, NextAt: d.NextAt, Attempts: int(d.Attempts), Error: d.Error}
		if d.ResponseCode.Valid {
			v.ResponseCode = &d.ResponseCode.Int32
		}
		out.Deliveries = append(out.Deliveries, v)
	}
	return out, nil
}

// CreatePosKey makes a key and returns it for the only time.
func (s *Service) CreatePosKey(ctx context.Context, c *auth.Claims, id uuid.UUID, name string) (PosKey, string, error) {
	if err := ownsOutlet(c, id); err != nil {
		return PosKey{}, "", err
	}
	name = strings.Join(strings.Fields(name), " ")
	if n := len([]rune(name)); n < 2 || n > 40 {
		return PosKey{}, "", invalid("a name of 2 to 40 letters is required")
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return PosKey{}, "", err
	}
	key := posKeyStart + base64.RawURLEncoding.EncodeToString(b)
	hash := sha256.Sum256([]byte(key)) // the key is random and long, so a plain hash is enough
	uid, _ := c.UserID()
	var out PosKey
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockPos(ctx, id.String()); err != nil {
			return err
		}
		have, err := q.ListPosKeys(ctx, id)
		if err != nil {
			return err
		}
		if len(have) >= maxPosKeys {
			return newErr(http.StatusConflict, "too_many_keys", "remove a key you no longer use first")
		}
		k, err := q.InsertPosKey(ctx, ordersdb.InsertPosKeyParams{RestaurantID: id, Name: name, Hint: key[len(key)-4:], Hash: hash[:], CreatedBy: uid})
		out = posKeyView(k)
		return err
	})
	if err != nil {
		return PosKey{}, "", err
	}
	return out, key, nil
}

// RevokePosKey stops a key at once.
func (s *Service) RevokePosKey(ctx context.Context, c *auth.Claims, id, key uuid.UUID) error {
	if err := ownsOutlet(c, id); err != nil {
		return err
	}
	n, err := s.q.RevokePosKey(ctx, ordersdb.RevokePosKeyParams{ID: key, RestaurantID: id})
	if err == nil && n == 0 {
		return errNotFound
	}
	return err
}

// SavePosWebhook sets where orders go; an empty address stops them.
func (s *Service) SavePosWebhook(ctx context.Context, c *auth.Claims, id uuid.UUID, address string, newSecret bool) (*PosSetup, error) {
	if err := ownsOutlet(c, id); err != nil {
		return nil, err
	}
	address = strings.TrimSpace(address)
	if address != "" {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || len(address) > 500 || (u.Scheme != "https" && !(s.posLocal && u.Scheme == "http")) {
			return nil, newErr(http.StatusBadRequest, "bad_address", "the address must start with https://")
		}
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockPos(ctx, id.String()); err != nil {
			return err
		}
		if address == "" {
			if err := q.DropPosDeliveries(ctx, id); err != nil {
				return err
			}
			return q.DeletePosWebhook(ctx, id)
		}
		if _, err := q.SavePosWebhook(ctx, ordersdb.SavePosWebhookParams{RestaurantID: id, Url: address}); err != nil {
			return err
		}
		if newSecret {
			_, err := q.NewPosSecret(ctx, id)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.PosSetupFor(ctx, c, id)
}

// TestPosWebhook queues a test message; it is sent within a second or two.
func (s *Service) TestPosWebhook(ctx context.Context, c *auth.Claims, id uuid.UUID) error {
	if err := ownsOutlet(c, id); err != nil {
		return err
	}
	n, err := s.q.QueuePosTest(ctx, id)
	if err == nil && n == 0 {
		return errNotFound
	}
	return err
}

// ---------- The partner API ----------

var errPosKey = newErr(http.StatusUnauthorized, "bad_key", "this key isn't valid; make a new one in the restaurant dashboard")

// posClaims is the till as a member of the outlet's kitchen. The order's
// history names the key.
func (s *Service) posClaims(ctx context.Context, key string) (*auth.Claims, uuid.UUID, error) {
	if !strings.HasPrefix(key, posKeyStart) || len(key) > 100 {
		return nil, uuid.Nil, errPosKey
	}
	hash := sha256.Sum256([]byte(key))
	k, err := s.q.FindPosKey(ctx, hash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, uuid.Nil, errPosKey
	}
	if err != nil {
		return nil, uuid.Nil, err
	}
	now := time.Now()
	if !s.posLimit.allow(k.ID, now) {
		return nil, uuid.Nil, newErr(http.StatusTooManyRequests, "too_many_requests", fmt.Sprintf("at most %d requests a minute", posPerMinute))
	}
	if k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) > 5*time.Minute {
		if err := s.q.TouchPosKey(ctx, k.ID); err != nil {
			return nil, uuid.Nil, err
		}
	}
	c := &auth.Claims{App: "restaurant", Roles: []auth.Role{{Name: auth.RoleRestaurantStaff, Scope: &k.RestaurantID}}}
	c.Subject = k.ID.String()
	return c, k.RestaurantID, nil
}

// posLimiter counts each key's requests in the current minute.
type posLimiter struct {
	mu     sync.Mutex
	minute int64
	used   map[uuid.UUID]int
}

func (l *posLimiter) allow(key uuid.UUID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := now.Unix() / 60; l.used == nil || m != l.minute {
		l.minute, l.used = m, map[uuid.UUID]int{}
	}
	l.used[key]++
	return l.used[key] <= posPerMinute
}

// PosItem is one line for the till.
type PosItem struct {
	ItemID         uuid.UUID   `json:"item_id"`
	Code           *string     `json:"code"` // the till's own; null when the dish isn't linked
	Name           string      `json:"name"`
	Options        string      `json:"options"`
	VariantID      *uuid.UUID  `json:"variant_id"`
	AddonIDs       []uuid.UUID `json:"addon_ids"`
	Quantity       int         `json:"quantity"`
	UnitPricePaise int64       `json:"unit_price_paise"`
	IsVeg          bool        `json:"is_veg"`
	ForName        string      `json:"for_name"`
}

// PosOrder is an order for the till: what the kitchen screen shows, without
// who the customer is or where they live.
type PosOrder struct {
	ID                      uuid.UUID  `json:"id"`
	Code                    string     `json:"code"`
	Status                  string     `json:"status"`
	Fulfilment              string     `json:"fulfilment"`
	Items                   []PosItem  `json:"items"`
	Note                    string     `json:"note"`
	HideBill                bool       `json:"hide_bill"`
	ItemsTotalPaise         int64      `json:"items_total_paise"`
	RestaurantDiscountPaise int64      `json:"restaurant_discount_paise"`
	FoodTaxPaise            int64      `json:"food_tax_paise"`
	PaymentMethod           string     `json:"payment_method"`
	PrepTimeMinutes         *int32     `json:"prep_time_minutes"`
	CancelReason            string     `json:"cancel_reason"`
	PlacedAt                time.Time  `json:"placed_at"`
	ScheduledFor            *time.Time `json:"scheduled_for"`
	AcceptedAt              *time.Time `json:"accepted_at"`
	ReadyAt                 *time.Time `json:"ready_at"`
	PickedUpAt              *time.Time `json:"picked_up_at"`
	DeliveredAt             *time.Time `json:"delivered_at"`
}

func (s *Service) posOrders(ctx context.Context, restaurant uuid.UUID, vs []OrderView) []PosOrder {
	codes := s.posCodes(ctx, restaurant)
	out := make([]PosOrder, 0, len(vs))
	for _, v := range vs {
		p := PosOrder{
			ID: v.ID, Code: v.Code, Status: v.Status, Fulfilment: v.Fulfilment, Items: []PosItem{}, Note: v.DeliveryNote, HideBill: v.HideBill,
			ItemsTotalPaise: v.Bill.ItemsTotalPaise, RestaurantDiscountPaise: v.Bill.RestaurantDiscountPaise, FoodTaxPaise: v.Bill.FoodTaxPaise,
			PaymentMethod: v.PaymentMethod, PrepTimeMinutes: v.PrepTimeMinutes, CancelReason: v.CancelReason, PlacedAt: v.PlacedAt,
			ScheduledFor: v.ScheduledFor, AcceptedAt: v.AcceptedAt, ReadyAt: v.ReadyAt, PickedUpAt: v.PickedUpAt, DeliveredAt: v.DeliveredAt,
		}
		for _, i := range v.Items {
			it := PosItem{ItemID: i.ItemID, Name: i.Name, Options: i.Options, VariantID: i.VariantID, AddonIDs: i.AddonIDs, Quantity: i.Quantity, UnitPricePaise: i.UnitPricePaise, IsVeg: i.IsVeg, ForName: i.ForName}
			if it.AddonIDs == nil {
				it.AddonIDs = []uuid.UUID{}
			}
			if code, ok := codes[i.ItemID]; ok {
				it.Code = &code
			}
			p.Items = append(p.Items, it)
		}
		out = append(out, p)
	}
	return out
}

// PosCatalog is the catalog's side of a till's requests.
type PosCatalog interface {
	// PosCodes are the till's codes by dish.
	PosCodes(ctx context.Context, restaurant uuid.UUID) (map[uuid.UUID]string, error)
	// PosForward passes a request on and returns the answer as it is.
	PosForward(ctx context.Context, method string, restaurant uuid.UUID, what string, body []byte) (int, []byte, error)
}

type posCodeCache struct {
	mu  sync.Mutex
	got map[uuid.UUID]posCodeEntry
}

type posCodeEntry struct {
	codes map[uuid.UUID]string
	at    time.Time
}

// posCodes never fails an order: without the catalog the codes are left out.
func (s *Service) posCodes(ctx context.Context, restaurant uuid.UUID) map[uuid.UUID]string {
	now := time.Now()
	s.posCodeCache.mu.Lock()
	e, ok := s.posCodeCache.got[restaurant]
	s.posCodeCache.mu.Unlock()
	if ok && now.Sub(e.at) < posCodesFresh {
		return e.codes
	}
	codes, err := s.pos.PosCodes(ctx, restaurant)
	if err != nil {
		s.log.Warn("orders: till codes", "restaurant", restaurant, "err", err)
		return e.codes
	}
	s.posCodeCache.mu.Lock()
	defer s.posCodeCache.mu.Unlock()
	if s.posCodeCache.got == nil {
		s.posCodeCache.got = map[uuid.UUID]posCodeEntry{}
	}
	s.posCodeCache.got[restaurant] = posCodeEntry{codes, now}
	return codes
}

func (s *Service) forgetPosCodes(restaurant uuid.UUID) {
	s.posCodeCache.mu.Lock()
	delete(s.posCodeCache.got, restaurant)
	s.posCodeCache.mu.Unlock()
}

// SetPosCatalog wires the catalog for tills. local also lets webhooks go to
// this machine and plain http, for development.
func (s *Service) SetPosCatalog(c PosCatalog, local bool) { s.pos, s.posLocal = c, local }

// PosBoard are the outlet's open orders.
func (s *Service) PosBoard(ctx context.Context, c *auth.Claims, restaurant uuid.UUID) ([]PosOrder, error) {
	vs, err := s.RestaurantBoard(ctx, c, restaurant)
	if err != nil {
		return nil, err
	}
	return s.posOrders(ctx, restaurant, vs), nil
}

// PosOrderByID is one order of the outlet, open or closed.
func (s *Service) PosOrderByID(ctx context.Context, c *auth.Claims, restaurant, id uuid.UUID) (*PosOrder, error) {
	v, err := s.Get(ctx, c, id)
	if err != nil {
		return nil, err
	}
	return &s.posOrders(ctx, restaurant, []OrderView{*v})[0], nil
}

// PosStatus is what the till did with an order.
type PosStatus struct {
	Status      string `json:"status"`
	PrepMinutes int    `json:"prep_minutes"`
	Reason      string `json:"reason"`
	PickupCode  string `json:"pickup_code"`
}

// PosChange moves an order. Sending a status it already has is fine, so a
// till can safely send again after a lost answer.
func (s *Service) PosChange(ctx context.Context, c *auth.Claims, restaurant, id uuid.UUID, in PosStatus) (*PosOrder, error) {
	switch in.Status {
	case StatusAccepted, StatusRejected, StatusReady, StatusPickedUp:
	default:
		return nil, invalid("status must be accepted, rejected, ready or picked_up")
	}
	now, err := s.PosOrderByID(ctx, c, restaurant, id)
	if err != nil {
		return nil, err
	}
	if now.Status == in.Status {
		return now, nil
	}
	v, err := s.Transition(ctx, c, id, Change{To: in.Status, PrepMinutes: in.PrepMinutes, Reason: in.Reason, OTP: in.PickupCode})
	if err != nil {
		return nil, err
	}
	return &s.posOrders(ctx, restaurant, []OrderView{*v})[0], nil
}

// ---------- Catalog client ----------

// PosForward implements PosCatalog.
func (c *HTTPCatalog) PosForward(ctx context.Context, method string, restaurant uuid.UUID, what string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/internal/v1/pos/"+restaurant.String()+"/"+what, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := &http.Client{Timeout: 30 * time.Second} // a big menu takes longer than a price check
	res, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("catalog pos: %w", err)
	}
	defer res.Body.Close()
	b, err := readAll(res.Body, 8<<20)
	return res.StatusCode, b, err
}
