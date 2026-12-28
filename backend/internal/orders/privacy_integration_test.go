package orders

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

// Standing, "Download my data" and erasure of a deleted customer (#31).
func TestPrivacyErase(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.svc.SetBlobs(blob.Disk{Dir: t.TempDir()})
	cid, _ := f.customer.UserID()

	o, err := f.svc.Place(ctx, cid, PlaceRequest{Cart: f.cart(), PaymentMethod: "cod", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if open, wallet, err := f.svc.Standing(ctx, cid); err != nil || open != 1 || wallet != 0 {
		t.Fatalf("standing with an open order: %d %d %v", open, wallet, err)
	}
	if _, err := f.svc.Transition(ctx, f.customer, o.ID, Change{To: StatusCancelled, Reason: "changed my mind"}); err != nil {
		t.Fatal(err)
	}
	d := f.delivered(t, ctx)
	if _, err := f.svc.pool.Exec(ctx, `UPDATE orders.orders SET delivery_note = 'Ring twice' WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	exec(t, f, `INSERT INTO payments.wallets (customer_id, balance_paise) VALUES ($1, 5000)`, cid)
	exec(t, f, `INSERT INTO payments.wallet_txns (customer_id, amount_paise, kind, balance_after_paise) VALUES ($1, 5000, 'adjustment', 5000)`, cid)
	if open, wallet, _ := f.svc.Standing(ctx, cid); open != 0 || wallet != 5000 {
		t.Fatalf("standing after delivery: %d %d", open, wallet)
	}

	raw, err := f.svc.MyData(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Orders []struct {
			Code            string           `json:"code"`
			DeliveryAddress string           `json:"delivery_address"`
			Items           []map[string]any `json:"items"`
			DeliveryOTP     string           `json:"delivery_otp"`
		} `json:"orders"`
		Wallet struct {
			BalancePaise int64 `json:"balance_paise"`
		} `json:"wallet"`
		Ratings []any `json:"ratings"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Orders) != 2 || len(data.Orders[0].Items) != 2 || data.Orders[0].DeliveryAddress == "" || data.Orders[0].DeliveryOTP != "" ||
		data.Wallet.BalancePaise != 5000 || data.Ratings == nil {
		t.Fatalf("my data: %s", raw)
	}

	if err := privacy.EraseOne(ctx, f.svc.pool, "orders", cid, f.svc.Erase); err == nil {
		t.Fatal("erased without an erasure request")
	}
	exec(t, f, `INSERT INTO privacy.erasures (user_id, wallet_paise) VALUES ($1, 5000)`, cid)
	t.Cleanup(func() {
		exec(t, f, `DELETE FROM privacy.erasure_steps WHERE user_id = $1`, cid)
		exec(t, f, `DELETE FROM privacy.erasures WHERE user_id = $1`, cid)
	})
	pending, err := privacy.Pending(ctx, f.svc.pool, "orders")
	if err != nil || len(pending) == 0 {
		t.Fatalf("pending: %v %v", pending, err)
	}
	for range 2 { // safe to run twice
		if err := pgx.BeginFunc(ctx, f.svc.pool, func(tx pgx.Tx) error { return f.svc.Erase(ctx, tx, cid) }); err != nil {
			t.Fatal(err)
		}
	}
	if err := privacy.EraseOne(ctx, f.svc.pool, "orders", cid, f.svc.Erase); err != nil {
		t.Fatal(err)
	}
	var addr, note string
	var lat float64
	if err := f.svc.pool.QueryRow(ctx, `SELECT delivery_address, delivery_note, delivery_lat FROM orders.orders WHERE id = $1`, d.ID).Scan(&addr, &note, &lat); err != nil {
		t.Fatal(err)
	}
	if addr != "Deleted account" || note != "" || lat != 22.55 {
		t.Fatalf("order kept details: %q %q %v", addr, note, lat)
	}
	if _, wallet, _ := f.svc.Standing(ctx, cid); wallet != 0 {
		t.Fatalf("wallet not written off: %d", wallet)
	}
	if pending, _ := privacy.Pending(ctx, f.svc.pool, "orders"); slices.Contains(pending, cid) {
		t.Fatal("still pending")
	}
}

func exec(t *testing.T, f *fixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.svc.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
