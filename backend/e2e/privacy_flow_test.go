//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// TestPrivacyEndToEnd (#31): flags answer, a new customer downloads their
// data and deletes their account, every service erases its part, and an admin
// writes a breach into the log.
func TestPrivacyEndToEnd(t *testing.T) {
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

	var flags struct {
		Flags map[string]bool `json:"flags"`
	}
	phone := randomPhone()
	customer := phoneLogin(t, phone, "customer")
	call(t, "GET", catalogURL+"/v1/flags", customer, nil, &flags)
	if !flags.Flags["tips"] {
		t.Fatalf("tips flag should be on for a customer: %v", flags.Flags)
	}
	step("flags: tips is on for a customer")

	var mine struct {
		Profile struct {
			ID string `json:"id"`
		} `json:"profile"`
		Consents []struct {
			Purpose string `json:"purpose"`
			Granted bool   `json:"granted"`
		} `json:"consents"`
	}
	call(t, "GET", identityURL+"/v1/me/data", customer, nil, &mine)
	agreed := map[string]bool{}
	for _, c := range mine.Consents {
		agreed[c.Purpose] = c.Granted
	}
	if !agreed["terms"] || !agreed["privacy"] {
		t.Fatalf("signup consents missing: %+v", mine.Consents)
	}
	for _, u := range []string{ordersURL + "/v1/orders/my-data", notifyURL + "/v1/notify/my-data"} {
		if status, b := send(t, "GET", u, customer, nil); status != 200 {
			t.Fatalf("%s: %d %s", u, status, b)
		}
	}
	step("download my data: identity, orders and notify parts; terms and privacy consent on record")

	if status, b := send(t, "POST", identityURL+"/v1/me/delete", customer, map[string]any{"give_up_wallet_paise": 0}); status != 204 {
		t.Fatalf("delete account: %d %s", status, b)
	}
	waitFor(t, 45*time.Second, "every service to erase the account", func() bool {
		var done string
		if err := conn.QueryRow(ctx, `SELECT COALESCE(string_agg(service, ' ' ORDER BY service), '') FROM privacy.erasure_steps WHERE user_id = $1`, mine.Profile.ID).Scan(&done); err != nil {
			t.Fatal(err)
		}
		return done == "catalog dispatch identity ledger notify orders"
	})
	var status string
	var phoneLeft *string
	if err := conn.QueryRow(ctx, `SELECT status, phone FROM identity.users WHERE id = $1`, mine.Profile.ID).Scan(&status, &phoneLeft); err != nil {
		t.Fatal(err)
	}
	if status != "deleted" || phoneLeft != nil {
		t.Fatalf("user row after delete: status %s, phone %v", status, phoneLeft)
	}
	if code, _ := send(t, "GET", identityURL+"/v1/me/data", customer, nil); code == 200 {
		t.Fatal("deleted account can still read its data")
	}
	step("account deleted; identity, catalog, orders, dispatch, ledger and notify each erased their part")

	pw := "e2e privacy password 31"
	adminEmail := "e2e-privacy-admin-" + uuid.NewString()[:8] + "@e2e.test"
	makeStaff(t, ctx, identitydb.New(conn), adminEmail, pw, auth.RoleAdmin, uuid.NullUUID{})
	admin := staffLogin(t, adminEmail, pw, "admin")
	var breach struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	call(t, "POST", identityURL+"/v1/admin/breaches", admin, map[string]any{
		"title": "E2E test: lost laptop", "detected_at": time.Now().UTC().Format(time.RFC3339),
		"data_kinds": []string{"names", "phone_numbers"}, "people_affected": 0,
	}, &breach)
	if breach.ID == "" || breach.Status != "open" {
		t.Fatalf("breach not logged: %+v", breach)
	}
	call(t, "PUT", identityURL+"/v1/admin/breaches/"+breach.ID, admin, map[string]any{
		"title": "E2E test: lost laptop", "detected_at": time.Now().UTC().Format(time.RFC3339), "status": "closed",
		"data_kinds": []string{"names", "phone_numbers"}, "actions": "Test entry, closed by the e2e run",
	}, &breach)
	step("breach logged and closed by an admin")
}
