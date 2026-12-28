//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestOnlinePaymentEndToEnd pays through the test gateway's checkout page,
// cancels with a refund to the wallet, then pays the next order from the wallet.
func TestOnlinePaymentEndToEnd(t *testing.T) {
	ctx := context.Background()
	start := time.Now()
	step := func(format string, a ...any) {
		t.Logf("%6.2fs  %s", time.Since(start).Seconds(), fmt.Sprintf(format, a...))
	}
	conn, err := pgx.Connect(ctx, env("DATABASE_URL", "postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable"))
	if err != nil {
		t.Fatalf("connect to Postgres (is the app running? make demo): %v", err)
	}
	defer conn.Close(ctx)
	var restaurantID uuid.UUID
	var rLat, rLng float64
	if err := conn.QueryRow(ctx, `SELECT id, ST_Y(location::geometry), ST_X(location::geometry) FROM catalog.restaurants WHERE slug = $1`,
		restaurantSlug).Scan(&restaurantID, &rLat, &rLng); err != nil {
		t.Fatalf("find %s (seeded?): %v", restaurantSlug, err)
	}
	customer := phoneLogin(t, randomPhone(), "customer")

	var page struct {
		Menu []struct {
			Items []struct {
				ID          string `json:"id"`
				IsAvailable bool   `json:"is_available"`
				Variants    []any  `json:"variants"`
				AddonGroups []any  `json:"addon_groups"`
			} `json:"items"`
		} `json:"menu"`
	}
	call(t, "GET", catalogURL+"/v1/restaurants/"+restaurantID.String(), "", nil, &page)
	var itemID string
	for _, c := range page.Menu {
		for _, it := range c.Items {
			if itemID == "" && it.IsAvailable && len(it.Variants) == 0 && len(it.AddonGroups) == 0 {
				itemID = it.ID
			}
		}
	}
	if itemID == "" {
		t.Fatal("nothing plain in stock")
	}
	cart := func(method string) map[string]any {
		return map[string]any{
			"restaurant_id":   restaurantID,
			"lines":           []map[string]any{{"item_id": itemID, "quantity": 2}},
			"address":         map[string]any{"text": "E2E pay test, 5 Camac Street", "lat": rLat - 0.006, "lng": rLng + 0.004},
			"payment_method":  method,
			"idempotency_key": "e2e-pay-" + uuid.NewString(),
		}
	}
	type order struct {
		orderView
		PaymentStatus string `json:"payment_status"`
		RefundTo      string `json:"refund_to"`
	}
	get := func(id string) order {
		var o order
		call(t, "GET", ordersURL+"/v1/orders/"+id, customer, nil, &o)
		return o
	}

	// ---- Online: placed as awaiting_payment, paid on the checkout page ----
	var o order
	call(t, "POST", ordersURL+"/v1/orders", customer, cart("online"), &o)
	if o.Status != "awaiting_payment" {
		t.Fatalf("online order status = %s, want awaiting_payment", o.Status)
	}
	var link struct {
		CheckoutURL string `json:"checkout_url"`
	}
	call(t, "POST", ordersURL+"/v1/orders/"+o.ID+"/pay", customer, map[string]any{"return_url": "fdcustomer://payment-done"}, &link)
	checkout := link.CheckoutURL
	if strings.HasPrefix(checkout, "/") {
		checkout = ordersURL + checkout
	}
	if status, body := send(t, "GET", checkout, "", nil); status != 200 || !strings.Contains(string(body), "Test payment page") {
		t.Fatalf("checkout page: %d", status)
	}
	noFollow := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.PostForm(checkout, url.Values{"method": {"upi"}, "outcome": {"pay"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != "fdcustomer://payment-done?status=captured" {
		t.Fatalf("after paying: %d %q", res.StatusCode, loc)
	}
	call(t, "POST", ordersURL+"/v1/orders/"+o.ID+"/payment-check", customer, nil, &o)
	if o.Status != "placed" || o.PaymentStatus != "paid" {
		t.Fatalf("after paying: %s / %s", o.Status, o.PaymentStatus)
	}
	step("paid %d paise by UPI on the test page; order is placed", o.Bill.TotalPaise)

	// ---- Cancel, refund to the wallet ----
	call(t, "POST", ordersURL+"/v1/orders/"+o.ID+"/cancel", customer, map[string]any{"reason": "e2e", "refund_to": "wallet"}, nil)
	if c := get(o.ID); c.Status != "cancelled" || c.PaymentStatus != "refunded" || c.RefundTo != "wallet" {
		t.Fatalf("after cancel: %+v", c)
	}
	var w struct {
		BalancePaise int64 `json:"balance_paise"`
	}
	call(t, "GET", ordersURL+"/v1/wallet", customer, nil, &w)
	if w.BalancePaise != o.Bill.TotalPaise {
		t.Fatalf("wallet = %d, want %d", w.BalancePaise, o.Bill.TotalPaise)
	}
	step("cancelled; %d paise back in the wallet at once", w.BalancePaise)

	// ---- Pay the next one from the wallet ----
	var o2 order
	call(t, "POST", ordersURL+"/v1/orders", customer, cart("wallet"), &o2)
	if o2.Status != "placed" || o2.PaymentStatus != "paid" {
		t.Fatalf("wallet order: %s / %s", o2.Status, o2.PaymentStatus)
	}
	call(t, "GET", ordersURL+"/v1/wallet", customer, nil, &w)
	if w.BalancePaise != o.Bill.TotalPaise-o2.Bill.TotalPaise {
		t.Fatalf("wallet after paying = %d", w.BalancePaise)
	}
	call(t, "POST", ordersURL+"/v1/orders/"+o2.ID+"/cancel", customer, map[string]any{"reason": "e2e"}, nil)
	call(t, "GET", ordersURL+"/v1/wallet", customer, nil, &w)
	if w.BalancePaise != o.Bill.TotalPaise {
		t.Fatalf("wallet after second refund = %d", w.BalancePaise)
	}
	step("paid from the wallet, cancelled, refunded to the wallet")
}
