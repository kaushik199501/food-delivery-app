package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

type fakeSMS struct {
	mu   sync.Mutex
	last map[string]string
}

func (f *fakeSMS) SendOTP(_ context.Context, phone, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last[phone] = code
	return nil
}

func (f *fakeSMS) code(phone string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last[phone]
}

func b64(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// newTestService needs a migrated Postgres (DATABASE_URL); Redis is in-process.
func newTestService(t *testing.T) (*Service, *fakeSMS, *miniredis.Miniredis) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE identity.users CASCADE`); err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	signer, err := auth.NewSigner(b64(32))
	if err != nil {
		t.Fatal(err)
	}
	sms := &fakeSMS{last: map[string]string{}}
	cfg := DefaultConfig()
	cfg.OTPPepper, cfg.EncKeyB64 = []byte(b64(32)), b64(32)
	svc, err := NewService(pool, rdb, sms, signer, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return svc, sms, mr
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want error %q, got %v", code, err)
	}
}

func TestCustomerSignupLoginRefreshLogout(t *testing.T) {
	svc, sms, mr := newTestService(t)
	ctx := context.Background()
	const phone = "+919830012345"

	if err := svc.RequestOTP(ctx, "98300 12345", AppCustomer, "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, svc.RequestOTP(ctx, "9830012345", AppCustomer, "1.2.3.4"), "resend_too_soon")

	_, err := svc.VerifyOTP(ctx, phone, "000000x", AppCustomer)
	wantCode(t, err, "invalid_code")

	res, err := svc.VerifyOTP(ctx, phone, sms.code(phone), AppCustomer)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "signup_required" || res.SignupToken == "" {
		t.Fatalf("new number should need signup: %+v", res)
	}
	// The code is single use.
	_, err = svc.VerifyOTP(ctx, phone, sms.code(phone), AppCustomer)
	wantCode(t, err, "invalid_code")

	_, err = svc.SignupCustomer(ctx, res.SignupToken, "Child", time.Now().AddDate(-15, 0, 0).Format(time.DateOnly))
	wantCode(t, err, "underage")

	tok, err := svc.SignupCustomer(ctx, res.SignupToken, "Priya Sen", "1995-08-15")
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.verify.Verify(tok.AccessToken, auth.AudienceAccess)
	if err != nil || !c.Has(auth.RoleCustomer) || c.App != AppCustomer {
		t.Fatalf("bad access token: %+v %v", c, err)
	}
	_, err = svc.SignupCustomer(ctx, res.SignupToken, "Priya Sen", "1995-08-15")
	wantCode(t, err, "account_exists")

	// Log in again with OTP: existing user gets tokens straight away.
	mr.FastForward(time.Minute)
	if err := svc.RequestOTP(ctx, phone, AppCustomer, "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	res, err = svc.VerifyOTP(ctx, phone, sms.code(phone), AppCustomer)
	if err != nil || res.Status != "ok" || res.Tokens.User.FullName != "Priya Sen" {
		t.Fatalf("login failed: %+v %v", res, err)
	}
	// Not a rider.
	mr.FastForward(time.Minute)
	_ = svc.RequestOTP(ctx, phone, AppRider, "1.2.3.4")
	_, err = svc.VerifyOTP(ctx, phone, sms.code(phone), AppRider)
	wantCode(t, err, "not_registered")

	// Refresh rotates; reusing the old token kills the whole family.
	r1 := res.Tokens.RefreshToken
	t2, err := svc.Refresh(ctx, r1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Refresh(ctx, r1)
	wantCode(t, err, "invalid_token")
	_, err = svc.Refresh(ctx, t2.RefreshToken)
	wantCode(t, err, "invalid_token")

	// Logout revokes the family of a fresh login.
	if err := svc.Logout(ctx, tok.RefreshToken); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Refresh(ctx, tok.RefreshToken)
	wantCode(t, err, "invalid_token")
}

func TestOTPAttemptLimit(t *testing.T) {
	svc, sms, _ := newTestService(t)
	ctx := context.Background()
	const phone = "+919000000001"
	if err := svc.RequestOTP(ctx, phone, AppCustomer, "5.6.7.8"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < otpMaxAttempts; i++ {
		_, err := svc.VerifyOTP(ctx, phone, "999999", AppCustomer)
		wantCode(t, err, "invalid_code")
	}
	_, err := svc.VerifyOTP(ctx, phone, sms.code(phone), AppCustomer)
	wantCode(t, err, "too_many_attempts")
}

func TestStaffLoginWithTOTP(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	hash, _ := HashPassword("a long admin password")
	id, err := svc.q.CreateStaffUser(ctx, identitydb.CreateStaffUserParams{
		Email: pgtype.Text{String: "ops@example.com", Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true}, FullName: "Ops",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleAdmin}); err != nil {
		t.Fatal(err)
	}

	_, err = svc.StaffLogin(ctx, "ops@example.com", "wrong password!!", AppAdmin)
	wantCode(t, err, "invalid_credentials")
	_, err = svc.StaffLogin(ctx, "OPS@example.com", "a long admin password", AppRestaurant)
	wantCode(t, err, "forbidden")

	// First login: 2FA must be set up.
	res, err := svc.StaffLogin(ctx, "OPS@example.com", "a long admin password", AppAdmin)
	if err != nil || res.Status != "totp_setup_required" {
		t.Fatalf("want setup step: %+v %v", res, err)
	}
	_, err = svc.VerifyTOTP(ctx, res.MFAToken, "123456")
	wantCode(t, err, "invalid_token") // setup token can't skip to verify

	enr, err := svc.StartTOTPSetup(ctx, res.MFAToken)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := totp.GenerateCode(enr.Secret, time.Now())
	tok, err := svc.ConfirmTOTPSetup(ctx, res.MFAToken, code)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := svc.verify.Verify(tok.AccessToken, auth.AudienceAccess); err != nil || !c.Has(auth.RoleAdmin) {
		t.Fatalf("bad admin token: %v", err)
	}

	// Next login: verify step; the same code can't be replayed.
	res, err = svc.StaffLogin(ctx, "ops@example.com", "a long admin password", AppAdmin)
	if err != nil || res.Status != "totp_required" {
		t.Fatalf("want verify step: %+v %v", res, err)
	}
	_, err = svc.VerifyTOTP(ctx, res.MFAToken, code)
	wantCode(t, err, "invalid_code")
	svc.now = func() time.Time { return time.Now().Add(30 * time.Second) }
	next, _ := totp.GenerateCode(enr.Secret, svc.now())
	if _, err := svc.VerifyTOTP(ctx, res.MFAToken, next); err != nil {
		t.Fatal(err)
	}
}

func TestStaffLockout(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	for i := 0; i < loginFailMax; i++ {
		_, err := svc.StaffLogin(ctx, "nobody@example.com", "whatever password", AppAdmin)
		wantCode(t, err, "invalid_credentials")
	}
	_, err := svc.StaffLogin(ctx, "nobody@example.com", "whatever password", AppAdmin)
	wantCode(t, err, "locked")
}
