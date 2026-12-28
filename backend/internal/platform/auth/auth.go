// Package auth issues and verifies access tokens. The identity service signs
// tokens with an Ed25519 private key; every other service only needs the
// public key to verify them.
package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Token purposes, carried in the audience claim so a token minted for one
// step (for example the 2FA step of a staff login) can't be used as another.
const (
	AudienceAccess = "access"
	AudienceMFA    = "identity:mfa"
	AudienceSignup = "identity:signup"
)

const issuer = "identity"

// Role names.
const (
	RoleCustomer        = "customer"
	RoleRider           = "rider"
	RoleRestaurantOwner = "restaurant_owner"
	RoleRestaurantStaff = "restaurant_staff"
	// RoleApplicant signed up to list a restaurant and waits for approval.
	// It grants no access to any restaurant.
	RoleApplicant = "restaurant_applicant"
	RoleAdmin     = "admin"
)

// Role is one role a user holds, optionally scoped to one object
// (for restaurant roles, the restaurant ID).
type Role struct {
	Name  string     `json:"name"`
	Scope *uuid.UUID `json:"scope,omitempty"`
}

// Claims is the payload of every token this package signs.
type Claims struct {
	jwt.RegisteredClaims
	App   string `json:"app,omitempty"`
	Roles []Role `json:"roles,omitempty"`
	// Subject data for non-access tokens.
	Phone string `json:"phone,omitempty"`
	Step  string `json:"step,omitempty"`
}

// UserID parses the subject.
func (c *Claims) UserID() (uuid.UUID, error) { return uuid.Parse(c.Subject) }

// Has reports whether the user holds role (any scope).
func (c *Claims) Has(role string) bool {
	return slices.ContainsFunc(c.Roles, func(r Role) bool { return r.Name == role })
}

// HasScoped reports whether the user holds role for scope, or holds it unscoped.
func (c *Claims) HasScoped(role string, scope uuid.UUID) bool {
	return slices.ContainsFunc(c.Roles, func(r Role) bool {
		return r.Name == role && (r.Scope == nil || *r.Scope == scope)
	})
}

// Signer mints tokens. Only the identity service has one.
type Signer struct {
	key ed25519.PrivateKey
	now func() time.Time
}

// NewSigner takes a base64 Ed25519 seed (32 bytes).
func NewSigner(seedB64 string) (*Signer, error) {
	seed, err := base64.StdEncoding.DecodeString(seedB64)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("auth: private key must be a base64 32-byte Ed25519 seed")
	}
	return &Signer{key: ed25519.NewKeyFromSeed(seed), now: time.Now}, nil
}

// PublicKeyB64 returns the matching public key for other services' config.
func (s *Signer) PublicKeyB64() string {
	return base64.StdEncoding.EncodeToString(s.key.Public().(ed25519.PublicKey))
}

// Sign mints a token for subject with the given audience and lifetime.
func (s *Signer) Sign(c Claims, subject, audience string, ttl time.Duration) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(ttl)
	c.RegisteredClaims = jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   subject,
		Audience:  jwt.ClaimStrings{audience},
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, c).SignedString(s.key)
	return tok, exp, err
}

// Verifier checks tokens. Every service has one.
type Verifier struct {
	pub ed25519.PublicKey
	now func() time.Time
	// Audit, when set, records every change staff make through this service (#30).
	Audit Auditor
}

// NewVerifier takes a base64 Ed25519 public key.
func NewVerifier(pubB64 string) (*Verifier, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("auth: public key must be a base64 32-byte Ed25519 key")
	}
	return &Verifier{pub: pub, now: time.Now}, nil
}

// Verifier returns a verifier for the signer's own key.
func (s *Signer) Verifier() *Verifier {
	return &Verifier{pub: s.key.Public().(ed25519.PublicKey), now: s.now}
}

// ErrInvalidToken covers every reason a token is rejected.
var ErrInvalidToken = errors.New("auth: invalid token")

// Verify parses tok and checks signature, issuer, expiry and audience.
func (v *Verifier) Verify(tok, audience string) (*Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(tok, &c, func(*jwt.Token) (any, error) { return v.pub, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(v.now),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	return &c, nil
}

type ctxKey struct{}

// FromContext returns the claims set by Middleware.
func FromContext(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(ctxKey{}).(*Claims)
	return c, ok
}

// WithClaims stores claims in ctx (used by Middleware and in tests).
func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// Middleware requires a valid access token in "Authorization: Bearer ...".
// When roles are given, the user must hold at least one of them.
func (v *Verifier) Middleware(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			tok, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || tok == "" {
				unauthorized(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
				return
			}
			c, err := v.Verify(tok, AudienceAccess)
			if err != nil {
				unauthorized(w, http.StatusUnauthorized, "unauthenticated", "invalid or expired token")
				return
			}
			if len(roles) > 0 && !slices.ContainsFunc(roles, c.Has) {
				unauthorized(w, http.StatusForbidden, "forbidden", "missing required role")
				return
			}
			v.audited(c, w, r.WithContext(WithClaims(r.Context(), c)), next)
		})
	}
}

func unauthorized(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":{"code":%q,"message":%q}}`+"\n", code, msg)
}

// InternalKeyHeader carries the shared key for service-to-service calls.
const InternalKeyHeader = "X-Internal-Key"

// InternalOnly guards /internal routes with a shared key. It is a stopgap
// until services authenticate with signed service tokens; never expose
// /internal routes through the public load balancer.
func InternalOnly(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got := r.Header.Get(InternalKeyHeader)
			if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
				unauthorized(w, http.StatusUnauthorized, "unauthenticated", "internal endpoint")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Optional reads a bearer token when there is a valid one and carries on
// either way: for public pages that answer differently for signed-in people
// (feature flags). A bad or expired token is treated as no token.
func (v *Verifier) Optional() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && tok != "" {
				if c, err := v.Verify(tok, AudienceAccess); err == nil {
					r = r.WithContext(WithClaims(r.Context(), c))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
