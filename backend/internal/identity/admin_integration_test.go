package identity

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func TestAdminUsers(t *testing.T) {
	svc, sms, _ := newTestService(t)
	ctx := context.Background()

	mk := func(phone, name, role string) {
		t.Helper()
		id, err := svc.q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{Phone: pgtype.Text{String: phone, Valid: true}, FullName: name})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	mk("+919830000001", "Ananya Sen", auth.RoleCustomer)
	mk("+919830000002", "Rahul Das", auth.RoleRider)
	mk("+919830000003", "Bikash Roy", auth.RoleRider)

	riders, more, err := svc.AdminUsers(ctx, auth.RoleRider, "", httpx.Page{Limit: 1})
	if err != nil || len(riders) != 1 || !more {
		t.Fatalf("riders page: %d, more=%v, err=%v", len(riders), more, err)
	}
	if len(riders[0].Roles) != 1 || riders[0].Roles[0].Name != auth.RoleRider {
		t.Fatalf("roles not attached: %+v", riders[0])
	}
	found, _, _ := svc.AdminUsers(ctx, "", "ananya", httpx.Page{Limit: 10})
	if len(found) != 1 || found[0].Phone != "+919830000001" {
		t.Fatalf("search by name: %+v", found)
	}
	byPhone, _, _ := svc.AdminUsers(ctx, "", "0000003", httpx.Page{Limit: 10})
	if len(byPhone) != 1 || byPhone[0].FullName != "Bikash Roy" {
		t.Fatalf("search by phone: %+v", byPhone)
	}

	// A disabled rider can't log in.
	if err := svc.SetUserStatus(ctx, byPhone[0].ID, "gone"); err == nil {
		t.Fatal("bad status accepted")
	}
	if err := svc.SetUserStatus(ctx, byPhone[0].ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	// Refused before an SMS goes out.
	wantCode(t, svc.RequestOTP(ctx, "9830000003", AppRider, "203.0.113.9"), "account_disabled")
	if sms.code("+919830000003") != "" {
		t.Fatal("an OTP was sent to a disabled account")
	}
	// A customer number can't get a rider-app code.
	wantCode(t, svc.RequestOTP(ctx, "9830000001", AppRider, "203.0.113.9"), "not_registered")
	// Enabled again: the rider gets a code and can log in.
	if err := svc.SetUserStatus(ctx, byPhone[0].ID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestOTP(ctx, "9830000003", AppRider, "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.VerifyOTP(ctx, "9830000003", sms.code("+919830000003"), AppRider); err != nil || res.Status != "ok" {
		t.Fatalf("re-enabled rider login: %+v %v", res, err)
	}
}
