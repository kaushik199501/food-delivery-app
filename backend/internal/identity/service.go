// Package identity handles sign-up, login and tokens for every app.
//
// Customers and riders log in with a phone OTP. Restaurant and admin users
// log in with email + password + a mandatory TOTP second factor.
package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/audit"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

// Apps that can request tokens.
const (
	AppCustomer   = "customer"
	AppRider      = "rider"
	AppRestaurant = "restaurant"
	AppAdmin      = "admin"
)

// Steps carried in MFA tokens.
const (
	stepTOTPSetup  = "totp_setup"
	stepTOTPVerify = "totp_verify"
)

// Limits. Kept as constants for the demo; they move to admin settings later.
const (
	otpLength          = 6
	otpMaxAttempts     = 5
	otpResendCooldown  = 30 * time.Second
	otpPerPhonePerHour = 5
	otpPerIPPerHour    = 30
	loginFailMax       = 5
	loginFailWindow    = 15 * time.Minute
	totpIssuer         = "Food Delivery"
)

// Error is a failure the client can act on. Handlers turn it into JSON.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newErr(status int, code, msg string) *Error { return &Error{status, code, msg} }

var (
	ErrUnderage           = newErr(http.StatusUnprocessableEntity, "underage", fmt.Sprintf("you must be at least %d to use the app", MinAge))
	errInvalidCode        = newErr(http.StatusUnauthorized, "invalid_code", "the code is wrong or has expired")
	errTooManyAttempts    = newErr(http.StatusTooManyRequests, "too_many_attempts", "too many wrong codes; request a new one")
	errRateLimited        = newErr(http.StatusTooManyRequests, "rate_limited", "too many requests; try again later")
	errResendTooSoon      = newErr(http.StatusTooManyRequests, "resend_too_soon", "wait 30 seconds before asking for another code")
	errInvalidCredentials = newErr(http.StatusUnauthorized, "invalid_credentials", "email or password is wrong")
	errLocked             = newErr(http.StatusTooManyRequests, "locked", "too many failed logins; try again in 15 minutes")
	errInvalidToken       = newErr(http.StatusUnauthorized, "invalid_token", "the token is invalid or has expired")
	errNotRider           = newErr(http.StatusForbidden, "not_registered", "this number is not registered as a delivery partner")
	errNoAccess           = newErr(http.StatusForbidden, "forbidden", "this account cannot use this app")
	errDisabled           = newErr(http.StatusForbidden, "account_disabled", "this account is disabled")
	errAccountExists      = newErr(http.StatusConflict, "account_exists", "an account with this number already exists")
	errBadApp             = newErr(http.StatusBadRequest, "invalid_request", "unknown app")
)

func invalid(msg string) *Error { return newErr(http.StatusBadRequest, "invalid_request", msg) }

// Config holds secrets and lifetimes.
type Config struct {
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	MFATTL     time.Duration
	SignupTTL  time.Duration
	OTPTTL     time.Duration
	OTPPepper  []byte
	EncKeyB64  string // AES-256 key for TOTP secrets
}

// DefaultConfig returns the standard lifetimes; secrets must still be set.
func DefaultConfig() Config {
	return Config{
		AccessTTL:  15 * time.Minute,
		RefreshTTL: 30 * 24 * time.Hour,
		MFATTL:     5 * time.Minute,
		SignupTTL:  15 * time.Minute,
		OTPTTL:     5 * time.Minute,
	}
}

// Service implements the identity flows.
type Service struct {
	pool   *pgxpool.Pool
	q      *identitydb.Queries
	rdb    *redis.Client
	lim    limiter
	sms    SMSSender
	signer *auth.Signer
	verify *auth.Verifier
	seal   *sealer
	cfg    Config
	now    func() time.Time
	log    *slog.Logger
	places geo.Places   // nil: no map lookups
	orders OrdersClient // account deletion (#31)
}

// NewService wires the identity service.
func NewService(pool *pgxpool.Pool, rdb *redis.Client, sms SMSSender, signer *auth.Signer, cfg Config, log *slog.Logger) (*Service, error) {
	if len(cfg.OTPPepper) < 16 {
		return nil, errors.New("identity: OTP pepper must be at least 16 bytes")
	}
	s, err := newSealer(cfg.EncKeyB64)
	if err != nil {
		return nil, err
	}
	verify := signer.Verifier()
	verify.Audit = audit.New(pool, "identity", log) // every staff change (#30)
	return &Service{
		pool: pool, q: identitydb.New(pool), rdb: rdb, lim: limiter{rdb}, sms: sms,
		signer: signer, verify: verify, seal: s, cfg: cfg, now: time.Now, log: log,
	}, nil
}

// User is the public view of an account.
type User struct {
	ID       uuid.UUID   `json:"id"`
	FullName string      `json:"full_name"`
	Phone    string      `json:"phone,omitempty"`
	Email    string      `json:"email,omitempty"`
	Roles    []auth.Role `json:"roles"`
}

// Tokens is returned by every successful login.
type Tokens struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	User             User      `json:"user"`
}

// LoginResult is either tokens or the next step to complete.
type LoginResult struct {
	Status      string  `json:"status"` // "ok", "signup_required", "totp_required", "totp_setup_required"
	Tokens      *Tokens `json:"tokens,omitempty"`
	SignupToken string  `json:"signup_token,omitempty"`
	MFAToken    string  `json:"mfa_token,omitempty"`
}

// ---------- Phone OTP (customers, riders) ----------

func otpKey(phone string) string { return "identity:otp:" + phone }

// RequestOTP sends a login code by SMS.
func (s *Service) RequestOTP(ctx context.Context, rawPhone, app, ip string) error {
	if app != AppCustomer && app != AppRider {
		return errBadApp
	}
	phone, err := NormalizePhone(rawPhone)
	if err != nil {
		return invalid(err.Error())
	}
	if over, err := s.lim.hit(ctx, "identity:otp-ip:"+ip, otpPerIPPerHour, time.Hour); err != nil {
		return err
	} else if over {
		return errRateLimited
	}
	// Don't send an SMS that can't lead to a login: a disabled account, or a
	// rider app login for a number our team never registered as a rider.
	if err := s.canGetOTP(ctx, phone, app); err != nil {
		return err
	}
	if fresh, err := s.lim.once(ctx, "identity:otp-cooldown:"+phone, otpResendCooldown); err != nil {
		return err
	} else if !fresh {
		return errResendTooSoon
	}
	if over, err := s.lim.hit(ctx, "identity:otp-phone:"+phone, otpPerPhonePerHour, time.Hour); err != nil {
		return err
	} else if over {
		return errRateLimited
	}

	code, err := randomDigits(otpLength)
	if err != nil {
		return err
	}
	key := otpKey(phone)
	pipe := s.rdb.TxPipeline()
	pipe.Del(ctx, key)
	pipe.HSet(ctx, key, "mac", macOTP(s.cfg.OTPPepper, phone, code), "attempts", 0)
	pipe.Expire(ctx, key, s.cfg.OTPTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	return s.sms.SendOTP(ctx, phone, code)
}

func (s *Service) canGetOTP(ctx context.Context, phone, app string) error {
	u, err := s.q.GetUserByPhone(ctx, pgtype.Text{String: phone, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		if app == AppRider {
			return errNotRider
		}
		return nil
	}
	if err != nil {
		return err
	}
	if u.Status != "active" {
		return errDisabled
	}
	if app == AppRider {
		roles, err := s.q.ListRoles(ctx, u.ID)
		if err != nil {
			return err
		}
		if !hasRole(roles, auth.RoleRider) {
			return errNotRider
		}
	}
	return nil
}

// VerifyOTP checks the code and logs the user in, or asks a new customer to sign up.
func (s *Service) VerifyOTP(ctx context.Context, rawPhone, code, app string) (*LoginResult, error) {
	if app != AppCustomer && app != AppRider {
		return nil, errBadApp
	}
	phone, err := NormalizePhone(rawPhone)
	if err != nil {
		return nil, invalid(err.Error())
	}
	key := otpKey(phone)
	stored, err := s.rdb.HGet(ctx, key, "mac").Result()
	if errors.Is(err, redis.Nil) {
		return nil, errInvalidCode
	} else if err != nil {
		return nil, err
	}
	attempts, err := s.rdb.HIncrBy(ctx, key, "attempts", 1).Result()
	if err != nil {
		return nil, err
	}
	if attempts > otpMaxAttempts {
		s.rdb.Del(ctx, key)
		return nil, errTooManyAttempts
	}
	if !hmac.Equal([]byte(stored), []byte(macOTP(s.cfg.OTPPepper, phone, code))) {
		return nil, errInvalidCode
	}
	// One use only: whoever deletes the key first wins.
	if n, err := s.rdb.Del(ctx, key).Result(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, errInvalidCode
	}

	u, err := s.q.GetUserByPhone(ctx, pgtype.Text{String: phone, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		if app == AppRider {
			return nil, errNotRider
		}
		tok, _, err := s.signer.Sign(auth.Claims{Phone: phone}, phone, auth.AudienceSignup, s.cfg.SignupTTL)
		if err != nil {
			return nil, err
		}
		return &LoginResult{Status: "signup_required", SignupToken: tok}, nil
	}
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		return nil, errDisabled
	}
	roles, err := s.q.ListRoles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	switch app {
	case AppRider:
		if !hasRole(roles, auth.RoleRider) {
			return nil, errNotRider
		}
	case AppCustomer:
		// Anyone with a verified phone may order food, riders included.
		if !hasRole(roles, auth.RoleCustomer) {
			if err := s.q.AddRole(ctx, identitydb.AddRoleParams{UserID: u.ID, Role: auth.RoleCustomer}); err != nil {
				return nil, err
			}
		}
	}
	t, err := s.issue(ctx, s.q, u.ID, app, uuid.New())
	if err != nil {
		return nil, err
	}
	return &LoginResult{Status: "ok", Tokens: t}, nil
}

// SignupCustomer creates a customer account after a verified OTP.
func (s *Service) SignupCustomer(ctx context.Context, signupToken, rawName, rawDOB string) (*Tokens, error) {
	c, err := s.verify.Verify(signupToken, auth.AudienceSignup)
	if err != nil || c.Phone == "" {
		return nil, errInvalidToken
	}
	name, err := ValidateName(rawName)
	if err != nil {
		return nil, invalid(err.Error())
	}
	dob, err := ParseDOB(rawDOB, s.now())
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, invalid(err.Error())
	}

	var t *Tokens
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		id, err := q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{
			Phone:       pgtype.Text{String: c.Phone, Valid: true},
			FullName:    name,
			DateOfBirth: pgtype.Date{Time: dob, Valid: true},
		})
		if isUniqueViolation(err) {
			return errAccountExists
		}
		if err != nil {
			return err
		}
		if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleCustomer}); err != nil {
			return err
		}
		// Signing up is agreeing to the terms and privacy notice shown on
		// that screen (#31): keep the proof, with the version.
		for _, p := range []string{privacy.Terms, privacy.Privacy} {
			if err := privacy.Record(ctx, tx, id, p, true, privacy.PolicyVersion, AppCustomer); err != nil {
				return err
			}
		}
		t, err = s.issue(ctx, q, id, AppCustomer, uuid.New())
		return err
	})
	return t, err
}

// ---------- Email + password + TOTP (restaurant, admin) ----------

// StaffLogin checks email and password, then always asks for the second factor.
func (s *Service) StaffLogin(ctx context.Context, rawEmail, password, app string) (*LoginResult, error) {
	if app != AppRestaurant && app != AppAdmin {
		return nil, errBadApp
	}
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return nil, errInvalidCredentials
	}
	failKey := "identity:login-fail:" + email
	if n, err := s.lim.count(ctx, failKey); err != nil {
		return nil, err
	} else if n >= loginFailMax {
		return nil, errLocked
	}

	u, err := s.q.GetStaffByEmail(ctx, pgtype.Text{String: email, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		CheckPassword(dummyHash, password) // same timing as a wrong password
		_, _ = s.lim.hit(ctx, failKey, loginFailMax, loginFailWindow)
		return nil, errInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if !u.PasswordHash.Valid || !CheckPassword(u.PasswordHash.String, password) {
		_, _ = s.lim.hit(ctx, failKey, loginFailMax, loginFailWindow)
		return nil, errInvalidCredentials
	}
	if u.Status != "active" {
		return nil, errDisabled
	}
	roles, err := s.q.ListRoles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if !appAllowed(app, roles) {
		return nil, errNoAccess
	}

	step, status := stepTOTPVerify, "totp_required"
	if !u.TotpEnabled {
		step, status = stepTOTPSetup, "totp_setup_required"
	}
	tok, _, err := s.signer.Sign(auth.Claims{App: app, Step: step}, u.ID.String(), auth.AudienceMFA, s.cfg.MFATTL)
	if err != nil {
		return nil, err
	}
	return &LoginResult{Status: status, MFAToken: tok}, nil
}

// TOTPEnrollment is shown once as a QR code in the dashboard.
type TOTPEnrollment struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauth_url"`
}

// StartTOTPSetup creates a new TOTP secret for a staff user who has none yet.
func (s *Service) StartTOTPSetup(ctx context.Context, mfaToken string) (*TOTPEnrollment, error) {
	c, err := s.mfaClaims(mfaToken, stepTOTPSetup)
	if err != nil {
		return nil, err
	}
	id, _ := c.UserID()
	u, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return nil, errInvalidToken
	}
	if u.TotpEnabled {
		return nil, errInvalidToken // already enrolled; log in again to verify instead
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: totpIssuer, AccountName: u.Email.String})
	if err != nil {
		return nil, err
	}
	box, err := s.seal.seal([]byte(key.Secret()))
	if err != nil {
		return nil, err
	}
	if err := s.q.SetTOTPSecret(ctx, identitydb.SetTOTPSecretParams{ID: id, TotpSecretEnc: box}); err != nil {
		return nil, err
	}
	return &TOTPEnrollment{Secret: key.Secret(), OTPAuthURL: key.URL()}, nil
}

// ConfirmTOTPSetup turns 2FA on once the user proves the authenticator works.
func (s *Service) ConfirmTOTPSetup(ctx context.Context, mfaToken, code string) (*Tokens, error) {
	c, err := s.mfaClaims(mfaToken, stepTOTPSetup)
	if err != nil {
		return nil, err
	}
	id, _ := c.UserID()
	if err := s.checkTOTP(ctx, id, code); err != nil {
		return nil, err
	}
	if err := s.q.EnableTOTP(ctx, id); err != nil {
		return nil, err
	}
	return s.finishStaffLogin(ctx, id, c.App)
}

// VerifyTOTP completes a staff login.
func (s *Service) VerifyTOTP(ctx context.Context, mfaToken, code string) (*Tokens, error) {
	c, err := s.mfaClaims(mfaToken, stepTOTPVerify)
	if err != nil {
		return nil, err
	}
	id, _ := c.UserID()
	if err := s.checkTOTP(ctx, id, code); err != nil {
		return nil, err
	}
	return s.finishStaffLogin(ctx, id, c.App)
}

func (s *Service) finishStaffLogin(ctx context.Context, id uuid.UUID, app string) (*Tokens, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	_ = s.lim.reset(ctx, "identity:login-fail:"+u.Email.String)
	return s.issue(ctx, s.q, id, app, uuid.New())
}

func (s *Service) mfaClaims(tok, step string) (*auth.Claims, error) {
	c, err := s.verify.Verify(tok, auth.AudienceMFA)
	if err != nil || c.Step != step {
		return nil, errInvalidToken
	}
	if _, err := c.UserID(); err != nil {
		return nil, errInvalidToken
	}
	return c, nil
}

func (s *Service) checkTOTP(ctx context.Context, id uuid.UUID, code string) error {
	failKey := "identity:totp-fail:" + id.String()
	if n, err := s.lim.count(ctx, failKey); err != nil {
		return err
	} else if n >= loginFailMax {
		return errLocked
	}
	u, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return errInvalidToken
	}
	if len(u.TotpSecretEnc) == 0 {
		return errInvalidToken
	}
	secret, err := s.seal.open(u.TotpSecretEnc)
	if err != nil {
		return fmt.Errorf("identity: open TOTP secret: %w", err)
	}
	ok, err := totp.ValidateCustom(code, string(secret), s.now(), totpOpts)
	if err != nil || !ok {
		_, _ = s.lim.hit(ctx, failKey, loginFailMax, loginFailWindow)
		return errInvalidCode
	}
	// A code stays valid for up to 90 s (one step either side); refuse reuse.
	if fresh, err := s.lim.once(ctx, "identity:totp-used:"+id.String()+":"+code, 2*time.Minute); err != nil {
		return err
	} else if !fresh {
		return errInvalidCode
	}
	_ = s.lim.reset(ctx, failKey)
	return nil
}

// ---------- Tokens ----------

// Refresh swaps a refresh token for a new pair. Each refresh token works once;
// presenting a used one revokes every token from that login.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*Tokens, error) {
	var (
		t      *Tokens
		reused bool
		family uuid.UUID
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, hashToken(refreshToken))
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidToken
		}
		if err != nil {
			return err
		}
		if rt.RevokedAt.Valid {
			reused, family = true, rt.FamilyID
			return errInvalidToken
		}
		if !rt.ExpiresAt.Time.After(s.now()) {
			return errInvalidToken
		}
		u, err := q.GetUserByID(ctx, rt.UserID)
		if err != nil {
			return err
		}
		if u.Status != "active" {
			return errDisabled
		}
		if err := q.RevokeRefreshToken(ctx, rt.ID); err != nil {
			return err
		}
		t, err = s.issue(ctx, q, rt.UserID, rt.App, rt.FamilyID)
		return err
	})
	if reused {
		s.log.Warn("identity: refresh token reuse; revoking family", "family", family)
		if rerr := s.q.RevokeRefreshFamily(ctx, family); rerr != nil {
			return nil, rerr
		}
	}
	return t, err
}

// Logout revokes every refresh token from the same login. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rt, err := q.GetRefreshTokenForUpdate(ctx, hashToken(refreshToken))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return q.RevokeRefreshFamily(ctx, rt.FamilyID)
	})
}

// Me returns the account behind an access token.
func (s *Service) Me(ctx context.Context, id uuid.UUID) (*User, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errInvalidToken
	}
	if err != nil {
		return nil, err
	}
	roles, err := s.q.ListRoles(ctx, id)
	if err != nil {
		return nil, err
	}
	return &User{ID: u.ID, FullName: u.FullName, Phone: u.Phone.String, Email: u.Email.String, Roles: toAuthRoles(roles)}, nil
}

func (s *Service) issue(ctx context.Context, q *identitydb.Queries, userID uuid.UUID, app string, family uuid.UUID) (*Tokens, error) {
	u, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListRoles(ctx, userID)
	if err != nil {
		return nil, err
	}
	roles := toAuthRoles(rows)
	access, accessExp, err := s.signer.Sign(auth.Claims{App: app, Roles: roles}, userID.String(), auth.AudienceAccess, s.cfg.AccessTTL)
	if err != nil {
		return nil, err
	}
	refresh, hash, err := newRefreshToken()
	if err != nil {
		return nil, err
	}
	refreshExp := s.now().Add(s.cfg.RefreshTTL)
	if err := q.InsertRefreshToken(ctx, identitydb.InsertRefreshTokenParams{
		UserID: userID, FamilyID: family, TokenHash: hash, App: app,
		ExpiresAt: pgtype.Timestamptz{Time: refreshExp, Valid: true},
	}); err != nil {
		return nil, err
	}
	return &Tokens{
		AccessToken: access, AccessExpiresAt: accessExp,
		RefreshToken: refresh, RefreshExpiresAt: refreshExp,
		User: User{ID: u.ID, FullName: u.FullName, Phone: u.Phone.String, Email: u.Email.String, Roles: roles},
	}, nil
}

// ---------- helpers ----------

func hasRole(rows []identitydb.ListRolesRow, role string) bool {
	for _, r := range rows {
		if r.Role == role {
			return true
		}
	}
	return false
}

func appAllowed(app string, rows []identitydb.ListRolesRow) bool {
	switch app {
	case AppAdmin:
		return slices.ContainsFunc(auth.StaffRoles, func(r string) bool { return hasRole(rows, r) })
	case AppRestaurant:
		return hasRole(rows, auth.RoleApplicant) || slices.ContainsFunc(auth.RestaurantRoles, func(r string) bool { return hasRole(rows, r) })
	}
	return false
}

func toAuthRoles(rows []identitydb.ListRolesRow) []auth.Role {
	out := make([]auth.Role, 0, len(rows))
	for _, r := range rows {
		ar := auth.Role{Name: r.Role}
		if r.ScopeID.Valid {
			id := r.ScopeID.UUID
			ar.Scope = &id
		}
		out = append(out, ar)
	}
	return out
}

func randomDigits(n int) (string, error) {
	max := big.NewInt(10)
	b := make([]byte, n)
	for i := range b {
		d, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = byte('0' + d.Int64())
	}
	return string(b), nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
