package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	sioredis "github.com/zishang520/socket.io/adapters/redis/v3"
	"github.com/zishang520/socket.io/adapters/redis/v3/adapter"
	client "github.com/zishang520/socket.io/clients/socket/v3"
	"github.com/zishang520/socket.io/v3/pkg/types"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type allowList map[uuid.UUID]bool

func (a allowList) CanWatch(_ context.Context, _ string, id uuid.UUID) (bool, error) {
	return a[id], nil
}

func signer(t *testing.T) *auth.Signer {
	t.Helper()
	s, err := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func token(t *testing.T, s *auth.Signer, user uuid.UUID, ttl time.Duration, roles ...auth.Role) string {
	t.Helper()
	tok, _, err := s.Sign(auth.Claims{App: "test", Roles: roles}, user.String(), auth.AudienceAccess, ttl)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func serve(t *testing.T, g *Gateway) string {
	t.Helper()
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(func() { g.Close(); srv.Close() })
	return srv.URL
}

// conn is a test client that records every event it gets.
type conn struct {
	s      *client.Socket
	mu     sync.Mutex
	events map[string][]map[string]any
	got    chan string
}

func dial(t *testing.T, url, tok string) (*conn, error) {
	t.Helper()
	opts := client.DefaultOptions()
	opts.SetTransports(types.NewSet(client.WebSocket))
	opts.SetReconnection(false)
	opts.SetAuth(map[string]any{"token": tok})
	opts.SetForceNew(true)
	s, err := client.Connect(url, opts)
	if err != nil {
		return nil, err
	}
	c := &conn{s: s, events: map[string][]map[string]any{}, got: make(chan string, 32)}
	t.Cleanup(func() { s.Disconnect() })
	ready := make(chan error, 1)
	_ = s.On("connect", func(...any) { ready <- nil })
	_ = s.On("connect_error", func(a ...any) { ready <- errFrom(a) })
	for _, ev := range []string{"order:updated", "offers:changed", "rider:location", "group:changed"} {
		_ = s.On(types.EventName(ev), func(a ...any) {
			m, _ := a[0].(map[string]any)
			c.mu.Lock()
			c.events[ev] = append(c.events[ev], m)
			c.mu.Unlock()
			c.got <- ev
		})
	}
	select {
	case err := <-ready:
		return c, err
	case <-time.After(5 * time.Second):
		t.Fatal("connect timed out")
	}
	return nil, nil
}

type connErr struct{ msg string }

func (e connErr) Error() string { return e.msg }

func errFrom(a []any) error {
	if len(a) > 0 {
		if err, ok := a[0].(error); ok {
			return err
		}
	}
	return connErr{"connect_error"}
}

// watch sends order:watch and waits for the ack.
func (c *conn) watch(t *testing.T, id uuid.UUID) map[string]any {
	t.Helper()
	res := make(chan map[string]any, 1)
	c.s.Timeout(5*time.Second).EmitWithAck("order:watch", map[string]any{"order_id": id.String()})(func(a []any, err error) {
		if err != nil {
			t.Error(err)
			res <- nil
			return
		}
		m, _ := a[0].(map[string]any)
		res <- m
	})
	return <-res
}

func (c *conn) expect(t *testing.T, ev string) map[string]any {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case got := <-c.got:
			if got == ev {
				c.mu.Lock()
				defer c.mu.Unlock()
				return c.events[ev][len(c.events[ev])-1]
			}
		case <-deadline:
			t.Fatalf("no %s within 3s", ev)
		}
	}
}

func (c *conn) expectNone(t *testing.T) {
	t.Helper()
	select {
	case ev := <-c.got:
		t.Fatalf("unexpected %s", ev)
	case <-time.After(300 * time.Millisecond):
	}
}

func orderMsg(t *testing.T, e orderEvent) []byte {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoomsAndForwarding(t *testing.T) {
	s := signer(t)
	order, restaurant, other := uuid.New(), uuid.New(), uuid.New()
	g := New(s.Verifier(), allowList{order: true}, Options{}, discard)
	url := serve(t, g)

	customer, rider := uuid.New(), uuid.New()
	cust, err := dial(t, url, token(t, s, customer, time.Minute, auth.Role{Name: auth.RoleCustomer}))
	if err != nil {
		t.Fatal(err)
	}
	kitchen, err := dial(t, url, token(t, s, uuid.New(), time.Minute, auth.Role{Name: auth.RoleRestaurantOwner, Scope: &restaurant}))
	if err != nil {
		t.Fatal(err)
	}
	rid, err := dial(t, url, token(t, s, rider, time.Minute, auth.Role{Name: auth.RoleRider}))
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := dial(t, url, token(t, s, uuid.New(), time.Minute, auth.Role{Name: auth.RoleCustomer}))
	if err != nil {
		t.Fatal(err)
	}

	if m := stranger.watch(t, other); m["ok"] != false || m["error"] != "forbidden" {
		t.Fatalf("watching a forbidden order: %v", m)
	}
	if m := cust.watch(t, order); m["ok"] != true {
		t.Fatalf("watch: %v", m)
	}

	// A new order reaches its restaurant and its customer, nobody else.
	if err := g.Forward(TopicOrderPlaced, orderMsg(t, orderEvent{OrderID: order, Code: "K7P-2QX", Status: "placed", CustomerID: customer, RestaurantID: restaurant})); err != nil {
		t.Fatal(err)
	}
	if m := kitchen.expect(t, "order:updated"); m["status"] != "placed" || m["code"] != "K7P-2QX" {
		t.Fatalf("restaurant got %v", m)
	}
	m := cust.expect(t, "order:updated")
	if m["order_id"] != order.String() {
		t.Fatalf("customer got %v", m)
	}
	// One message per socket even though the customer is in both the user and the order room.
	cust.expectNone(t)
	for _, key := range []string{"address", "delivery_otp", "pickup_otp", "customer_id"} {
		if _, leaked := m[key]; leaked {
			t.Fatalf("message carries %s", key)
		}
	}
	rid.expectNone(t)
	stranger.expectNone(t)

	// Once assigned, the rider gets order updates too.
	if err := g.Forward(TopicOrderStatusChanged, orderMsg(t, orderEvent{OrderID: order, Status: "accepted", CustomerID: customer, RestaurantID: restaurant, RiderID: &rider})); err != nil {
		t.Fatal(err)
	}
	if m := rid.expect(t, "order:updated"); m["rider_id"] != rider.String() {
		t.Fatalf("rider got %v", m)
	}
	kitchen.expect(t, "order:updated")

	offers, _ := json.Marshal(offersEvent{RiderID: rider, OrderID: order, Reason: "offered"})
	if err := g.Forward(TopicOffersChanged, offers); err != nil {
		t.Fatal(err)
	}
	if m := rid.expect(t, "offers:changed"); m["reason"] != "offered" {
		t.Fatalf("offers: %v", m)
	}

	loc, _ := json.Marshal(locationEvent{OrderID: order, Lat: 22.55, Lng: 88.35})
	if err := g.Forward(TopicRiderLocation, loc); err != nil {
		t.Fatal(err)
	}
	if m := cust.expect(t, "rider:location"); m["lat"] != 22.55 {
		t.Fatalf("location: %v", m)
	}
	kitchen.expectNone(t) // the restaurant didn't watch this order's map

	// A changed shared cart reaches the people in it, and nobody else.
	group, _ := json.Marshal(groupEvent{Code: "K74vf7XDrc", To: []uuid.UUID{customer}})
	if err := g.Forward(TopicGroup, group); err != nil {
		t.Fatal(err)
	}
	if m := cust.expect(t, "group:changed"); m["code"] != "K74vf7XDrc" {
		t.Fatalf("group: %v", m)
	}
	kitchen.expectNone(t)
}

func TestRejectsBadTokensAndDisconnectsOnExpiry(t *testing.T) {
	s := signer(t)
	g := New(s.Verifier(), allowList{}, Options{}, discard)
	url := serve(t, g)

	if _, err := dial(t, url, "not-a-token"); err == nil {
		t.Fatal("connected with a bad token")
	}
	c, err := dial(t, url, token(t, s, uuid.New(), 2*time.Second, auth.Role{Name: auth.RoleCustomer}))
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	_ = c.s.On("disconnect", func(...any) { close(gone) })
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("socket outlived its token")
	}
}

// Two gateway instances share rooms through Redis: an event forwarded by one
// reaches a socket connected to the other. Needs a real Redis (REDIS_URL).
func TestRedisAdapterAcrossInstances(t *testing.T) {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		t.Skip("REDIS_URL not set")
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	s := signer(t)
	order, customer := uuid.New(), uuid.New()
	prefix := "test-" + uuid.NewString()[:8]
	newGW := func() *Gateway {
		rdb := redis.NewClient(opt)
		t.Cleanup(func() { _ = rdb.Close() })
		rc := sioredis.NewRedisClient(context.Background(), rdb)
		rc.On("error", func(a ...any) { t.Log("redis:", a) })
		o := adapter.DefaultShardedRedisAdapterOptions()
		o.SetChannelPrefix(prefix)
		o.SetSubscriptionMode(sioredis.StaticSubscriptionMode) // as in cmd/realtime
		return New(s.Verifier(), allowList{order: true}, Options{Adapter: &adapter.ShardedRedisAdapterBuilder{Redis: rc, Opts: o}}, discard)
	}
	a, b := newGW(), newGW()
	urlB := serve(t, b)
	_ = serve(t, a)

	restaurant := uuid.New()
	kitchen, err := dial(t, urlB, token(t, s, uuid.New(), time.Minute, auth.Role{Name: auth.RoleRestaurantStaff, Scope: &restaurant}))
	if err != nil {
		t.Fatal(err)
	}
	cust, err := dial(t, urlB, token(t, s, customer, time.Minute, auth.Role{Name: auth.RoleCustomer}))
	if err != nil {
		t.Fatal(err)
	}
	if m := cust.watch(t, order); m["ok"] != true {
		t.Fatalf("watch: %v", m)
	}
	time.Sleep(500 * time.Millisecond) // let the adapters subscribe
	if err := a.Forward(TopicOrderPlaced, orderMsg(t, orderEvent{OrderID: order, Status: "placed", CustomerID: customer, RestaurantID: restaurant})); err != nil {
		t.Fatal(err)
	}
	if m := kitchen.expect(t, "order:updated"); m["status"] != "placed" || m["order_id"] != order.String() {
		t.Fatalf("got %v", m)
	}
	cust.expect(t, "order:updated")
	cust.expectNone(t) // in two matching rooms, still one message
	loc, _ := json.Marshal(locationEvent{OrderID: order, Lat: 22.5, Lng: 88.3})
	if err := a.Forward(TopicRiderLocation, loc); err != nil {
		t.Fatal(err)
	}
	if m := cust.expect(t, "rider:location"); m["lng"] != 88.3 {
		t.Fatalf("location: %v", m)
	}
}
