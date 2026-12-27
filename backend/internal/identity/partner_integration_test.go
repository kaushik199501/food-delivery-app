package identity

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestPartnerSignupAndGrant(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	in := PartnerSignup{Email: "Cook@Example.com", FullName: "Mita Das", Password: "a long kitchen password", DateOfBirth: "1990-04-02"}

	under := in
	under.DateOfBirth = time.Now().AddDate(-17, 0, 0).Format("2006-01-02")
	wantCode(t, svc.SignupPartner(ctx, under, "1.1.1.1"), "underage")
	short := in
	short.Password = "short"
	wantCode(t, svc.SignupPartner(ctx, short, "1.1.1.1"), "invalid_request")

	if err := svc.SignupPartner(ctx, in, "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, svc.SignupPartner(ctx, in, "1.1.1.1"), "email_taken")

	// The applicant can log in to the restaurant app (to fill the form), not admin.
	_, err := svc.StaffLogin(ctx, "cook@example.com", in.Password, AppAdmin)
	wantCode(t, err, "forbidden")
	res, err := svc.StaffLogin(ctx, "cook@example.com", in.Password, AppRestaurant)
	if err != nil {
		t.Fatal(err)
	}
	enr, err := svc.StartTOTPSetup(ctx, res.MFAToken)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := totp.GenerateCode(enr.Secret, time.Now())
	tok, err := svc.ConfirmTOTPSetup(ctx, res.MFAToken, code)
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.verify.Verify(tok.AccessToken, auth.AudienceAccess)
	if err != nil || !c.Has(auth.RoleApplicant) || c.Has(auth.RoleRestaurantOwner) {
		t.Fatalf("want applicant only: %+v %v", c, err)
	}

	// Approval: owner of exactly one restaurant, applicant role gone, and the
	// next refresh carries it. Granting twice is fine.
	uid, _ := c.UserID()
	rid := uuid.New()
	for range 2 {
		if err := svc.GrantOwner(ctx, uid, rid); err != nil {
			t.Fatal(err)
		}
	}
	next, err := svc.Refresh(ctx, tok.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = svc.verify.Verify(next.AccessToken, auth.AudienceAccess)
	if c.Has(auth.RoleApplicant) || !c.HasScoped(auth.RoleRestaurantOwner, rid) || c.HasScoped(auth.RoleRestaurantOwner, uuid.New()) {
		t.Fatalf("want scoped owner: %+v", c.Roles)
	}
	wantCode(t, svc.GrantOwner(ctx, uuid.New(), rid), "not_found")
}
