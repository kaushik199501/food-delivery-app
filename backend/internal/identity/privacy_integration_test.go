package identity

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

type fakeOrders struct{ st Standing }

func (f *fakeOrders) Standing(context.Context, uuid.UUID) (Standing, error) { return f.st, nil }

// Consent at sign-up, data download, account deletion and the breach log (#31).
func TestPrivacy(t *testing.T) {
	svc, sms, mr := newTestService(t)
	ctx := context.Background()
	if _, err := svc.pool.Exec(ctx, `TRUNCATE privacy.erasures, privacy.erasure_steps, privacy.breaches, privacy.consents`); err != nil {
		t.Fatal(err)
	}
	const phone = "+919830055555"
	signup := func() *Tokens {
		t.Helper()
		mr.FastForward(time.Minute)
		if err := svc.RequestOTP(ctx, phone, AppCustomer, "1.2.3.4"); err != nil {
			t.Fatal(err)
		}
		res, err := svc.VerifyOTP(ctx, phone, sms.code(phone), AppCustomer)
		if err != nil || res.Status != "signup_required" {
			t.Fatalf("verify: %+v %v", res, err)
		}
		tok, err := svc.SignupCustomer(ctx, res.SignupToken, "Priya Sen", "1995-08-15")
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	tok := signup()
	c, _ := svc.verify.Verify(tok.AccessToken, auth.AudienceAccess)
	id, _ := c.UserID()
	if _, err := svc.CreateAddress(ctx, id, AddressInput{Label: "home", House: "5 Camac Street", Area: "Park Street", Lat: 22.55, Lng: 88.35}); err != nil {
		t.Fatal(err)
	}
	d, err := svc.MyData(ctx, c)
	if err != nil || d.Profile.Phone != phone || len(d.Addresses) != 1 || len(d.Consents) != 2 || d.Consents[0].Version == "" {
		t.Fatalf("my data: %+v %v", d, err)
	}

	// Deletion: not while an order is open; a wallet balance must be given up.
	orders := &fakeOrders{st: Standing{OpenOrders: 1}}
	svc.SetOrders(orders)
	wantCode(t, svc.DeleteAccount(ctx, c, Deletion{}), "open_orders")
	orders.st = Standing{WalletPaise: 5000}
	wantCode(t, svc.DeleteAccount(ctx, c, Deletion{}), "wallet_balance")
	rider := &auth.Claims{Roles: []auth.Role{{Name: auth.RoleRider}}}
	rider.Subject = uuid.NewString()
	wantCode(t, svc.DeleteAccount(ctx, rider, Deletion{}), "not_self_serve")
	if err := svc.DeleteAccount(ctx, c, Deletion{GiveUpWalletPaise: 5000}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAccount(ctx, c, Deletion{GiveUpWalletPaise: 5000}); err != nil {
		t.Fatalf("second delete should be a no-op: %v", err)
	}
	var status, name string
	var phoneLeft *string
	var wallet int64
	if err := svc.pool.QueryRow(ctx, `SELECT u.status, u.full_name, u.phone, e.wallet_paise FROM identity.users u
		JOIN privacy.erasures e ON e.user_id = u.id WHERE u.id = $1`, id).Scan(&status, &name, &phoneLeft, &wallet); err != nil {
		t.Fatal(err)
	}
	if status != "deleted" || name != "Deleted account" || phoneLeft != nil || wallet != 5000 {
		t.Fatalf("erased row: %s %s %v %d", status, name, phoneLeft, wallet)
	}
	if left, _ := svc.Addresses(ctx, id); len(left) != 0 {
		t.Fatal("addresses kept")
	}
	if _, err := svc.Refresh(ctx, tok.RefreshToken); err == nil {
		t.Fatal("refresh token still works")
	}
	if _, err := svc.MyData(ctx, c); err == nil {
		t.Fatal("deleted account can still read its data")
	}
	// The same number can start again as a new person.
	if again := signup(); again.User.ID == id {
		t.Fatal("old account came back")
	}

	// Breach log.
	admin := uuid.New()
	_, err = svc.SaveBreach(ctx, nil, BreachInput{Title: "x", DetectedAt: time.Now()}, admin)
	wantCode(t, err, "invalid_request")
	_, err = svc.SaveBreach(ctx, nil, BreachInput{Title: "Lost laptop", DetectedAt: time.Now().Add(time.Hour)}, admin)
	wantCode(t, err, "invalid_request")
	b, err := svc.SaveBreach(ctx, nil, BreachInput{Title: "Lost laptop", DataKinds: []string{"names", "phone_numbers"}, PeopleAffected: 40,
		DetectedAt: time.Now().Add(-2 * time.Hour)}, admin)
	if err != nil || b.Status != "open" || b.BoardNotifiedAt != nil {
		t.Fatalf("breach: %+v %v", b, err)
	}
	now := time.Now()
	if b, err = svc.SaveBreach(ctx, &b.ID, BreachInput{Title: b.Title, DataKinds: b.DataKinds, PeopleAffected: 40, DetectedAt: b.DetectedAt,
		BoardNotifiedAt: &now, Status: "closed", Actions: "Remote wipe"}, admin); err != nil || b.BoardNotifiedAt == nil || b.Status != "closed" {
		t.Fatalf("update: %+v %v", b, err)
	}
	missing := uuid.New()
	_, err = svc.SaveBreach(ctx, &missing, BreachInput{Title: "Nope", DetectedAt: now.Add(-time.Hour)}, admin)
	wantCode(t, err, "not_found")
	if list, err := svc.Breaches(ctx); err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
}
