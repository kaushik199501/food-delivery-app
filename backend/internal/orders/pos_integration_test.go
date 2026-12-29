package orders

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

type fakePos struct {
	codes map[uuid.UUID]string
	seen  string
}

func (f *fakePos) PosCodes(context.Context, uuid.UUID) (map[uuid.UUID]string, error) {
	return f.codes, nil
}

func (f *fakePos) PosForward(_ context.Context, method string, _ uuid.UUID, what string, body []byte) (int, []byte, error) {
	f.seen = method + " " + what + " " + string(body)
	return http.StatusUnprocessableEntity, []byte(`{"error":{"code":"invalid_form"}}`), nil
}

// A restaurant's till (#48): keys, the partner API, and orders pushed with
// a signature and retries.
func TestPos(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cid, _ := f.customer.UserID()
	till := &fakePos{codes: map[uuid.UUID]string{f.biryani: "B1"}}
	f.svc.SetGiftSecret("test")
	f.svc.SetPosCatalog(till, true)

	// Keys: the owner's business only, shown once, gone when removed.
	manager := claims("restaurant", auth.Role{Name: auth.RoleRestaurantManager, Scope: &f.restaurant})
	_, _, err := f.svc.CreatePosKey(ctx, manager, f.restaurant, "Till")
	wantErr(t, err, "forbidden")
	_, err = f.svc.PosSetupFor(ctx, manager, f.restaurant)
	wantErr(t, err, "forbidden")
	k, key, err := f.svc.CreatePosKey(ctx, f.owner, f.restaurant, " Counter  till ")
	must(err)
	if k.Name != "Counter till" || !strings.HasSuffix(key, k.Hint) || !strings.HasPrefix(key, "fdpos_") {
		t.Fatalf("key %+v %s", k, key)
	}
	_, old, err := f.svc.CreatePosKey(ctx, f.owner, f.restaurant, "Old till")
	must(err)
	setup, err := f.svc.PosSetupFor(ctx, f.owner, f.restaurant)
	must(err)
	if len(setup.Keys) != 2 || setup.Webhook != nil {
		t.Fatalf("setup %+v", setup)
	}
	must(f.svc.RevokePosKey(ctx, f.owner, f.restaurant, setup.Keys[1].ID))
	for _, bad := range []string{"", "fdpos_nope", old} {
		_, _, err = f.svc.posClaims(ctx, bad)
		wantErr(t, err, "bad_key")
	}

	// Addresses.
	f.svc.posLocal = false
	for _, bad := range []string{"http://till.example", "ftp://x", "https://", "https://a:b@till.example", "nonsense"} {
		_, err = f.svc.SavePosWebhook(ctx, f.owner, f.restaurant, bad, false)
		wantErr(t, err, "bad_address")
	}
	f.svc.posLocal = true

	type hook struct {
		id, ts, sig string
		body        []byte
	}
	var got []hook
	answer := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, hook{r.Header.Get("webhook-id"), r.Header.Get("webhook-timestamp"), r.Header.Get("webhook-signature"), b})
		w.WriteHeader(answer)
	}))
	defer srv.Close()
	send := func() {
		t.Helper()
		_, err := f.svc.sendPosBatch(ctx, posClient(true))
		must(err)
	}

	// An order from before the till was connected never reaches it.
	before, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	must(err)
	setup, err = f.svc.SavePosWebhook(ctx, f.owner, f.restaurant, srv.URL, false)
	must(err)
	secret := setup.Webhook.Secret
	_, err = f.svc.Transition(ctx, f.owner, before.ID, Change{To: StatusRejected, Reason: "closing"})
	must(err)
	send()
	if len(got) != 0 {
		t.Fatalf("sent an unknown order: %s", got[0].body)
	}

	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	must(err)
	answer = http.StatusInternalServerError
	send()
	setup, _ = f.svc.PosSetupFor(ctx, f.owner, f.restaurant)
	d := setup.Deliveries[0]
	if len(got) != 1 || d.Attempts != 1 || d.NextAt == nil || d.DeliveredAt != nil || d.Error != "response" || *d.ResponseCode != 500 || d.OrderCode != o.Code {
		t.Fatalf("after a failure: %d %+v", len(got), d)
	}
	send() // not due yet
	if len(got) != 1 {
		t.Fatal("tried again at once")
	}
	answer = http.StatusNoContent
	_, err = f.svc.pool.Exec(ctx, `UPDATE orders.pos_deliveries SET next_at = now()`)
	must(err)
	send()
	setup, _ = f.svc.PosSetupFor(ctx, f.owner, f.restaurant)
	if d = setup.Deliveries[0]; len(got) != 2 || d.DeliveredAt == nil || d.NextAt != nil || got[0].id != got[1].id {
		t.Fatalf("second try: %+v", d)
	}
	h := got[1]
	if h.sig != signPos(secret, uuid.MustParse(h.id), h.ts, h.body) || h.sig == signPos(secret, uuid.MustParse(h.id), h.ts, []byte("{}")) {
		t.Fatal("signature")
	}
	var msg struct {
		Type string   `json:"type"`
		Data PosOrder `json:"data"`
	}
	must(json.Unmarshal(h.body, &msg))
	if msg.Type != "order.placed" || msg.Data.Status != StatusPlaced || len(msg.Data.Items) != 2 || *msg.Data.Items[0].Code != "B1" || msg.Data.Items[1].Code != nil {
		t.Fatalf("message %s", h.body)
	}
	if s := string(h.body); strings.Contains(s, "Park Street") || strings.Contains(s, cid.String()) || strings.Contains(s, o.DeliveryOTP) {
		t.Fatalf("told the till about the customer: %s", s)
	}

	// The till answers through the API, and may repeat itself.
	c, rid, err := f.svc.posClaims(ctx, key)
	must(err)
	if rid != f.restaurant {
		t.Fatal("wrong outlet")
	}
	_, err = f.svc.PosChange(ctx, c, rid, o.ID, PosStatus{Status: StatusDelivered})
	wantErr(t, err, "invalid_request")
	for range 2 {
		po, err := f.svc.PosChange(ctx, c, rid, o.ID, PosStatus{Status: StatusAccepted, PrepMinutes: 15})
		must(err)
		if po.Status != StatusAccepted || *po.PrepTimeMinutes != 15 {
			t.Fatalf("accepted %+v", po)
		}
	}
	must(f.svc.AssignRider(ctx, o.ID, f.riderID)) // no news for the kitchen
	send()
	if len(got) != 3 || !strings.Contains(string(got[2].body), `"order.updated"`) {
		t.Fatalf("%d messages", len(got))
	}
	board, err := f.svc.PosBoard(ctx, c, rid)
	must(err)
	if len(board) != 1 || board[0].ID != o.ID {
		t.Fatalf("board %+v", board)
	}
	elsewhere := uuid.New()
	stranger := claims("restaurant", auth.Role{Name: auth.RoleRestaurantStaff, Scope: &elsewhere})
	_, err = f.svc.PosOrderByID(ctx, stranger, elsewhere, o.ID)
	wantErr(t, err, "not_found")

	// Test message, a new secret, and off.
	must(f.svc.TestPosWebhook(ctx, f.owner, f.restaurant))
	send()
	if !strings.Contains(string(got[len(got)-1].body), `"type":"test"`) {
		t.Fatal("no test message")
	}
	setup, err = f.svc.SavePosWebhook(ctx, f.owner, f.restaurant, srv.URL, true)
	must(err)
	if setup.Webhook.Secret == secret {
		t.Fatal("secret didn't change")
	}
	_, err = f.svc.SavePosWebhook(ctx, f.owner, f.restaurant, "", false)
	must(err)
	n := len(got)
	_, err = f.svc.PosChange(ctx, c, rid, o.ID, PosStatus{Status: StatusReady})
	must(err)
	send()
	if len(got) != n {
		t.Fatal("sent after it was switched off")
	}
	wantErr(t, f.svc.TestPosWebhook(ctx, f.owner, f.restaurant), "not_found")
}

func TestPosAddresses(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.0.0.5": false, "172.16.3.4": false, "192.168.1.1": false, "169.254.169.254": false, "100.64.0.1": false,
		"0.0.0.0": false, "::1": false, "::ffff:127.0.0.1": false, "fe80::1": false, "fd00::1": false, "64:ff9b::a00:1": false, "224.0.0.1": false,
	} {
		if got := publicIP(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s public = %v", ip, got)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := posClient(false).Get(srv.URL); err == nil || !strings.Contains(err.Error(), "public internet") {
		t.Fatalf("reached our own machine: %v", err)
	}
	var l posLimiter
	id, now := uuid.New(), time.Now()
	for range posPerMinute {
		if !l.allow(id, now) {
			t.Fatal("stopped early")
		}
	}
	if l.allow(id, now) || !l.allow(uuid.New(), now) || !l.allow(id, now.Add(time.Minute)) {
		t.Fatal("limit")
	}
}
