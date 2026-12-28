package auth

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testSigner(t *testing.T) *Signer {
	t.Helper()
	seed := make([]byte, 32)
	_, _ = rand.Read(seed)
	s, err := NewSigner(base64.StdEncoding.EncodeToString(seed))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignVerifyAudienceAndExpiry(t *testing.T) {
	s := testSigner(t)
	v, err := NewVerifier(s.PublicKeyB64())
	if err != nil {
		t.Fatal(err)
	}
	rid := uuid.New()
	tok, _, err := s.Sign(Claims{App: "restaurant", Roles: []Role{{Name: RoleRestaurantOwner, Scope: &rid}}}, uuid.NewString(), AudienceAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c, err := v.Verify(tok, AudienceAccess)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasScoped(RoleRestaurantOwner, rid) || c.HasScoped(RoleRestaurantOwner, uuid.New()) || c.Has(RoleAdmin) {
		t.Fatalf("role checks wrong: %+v", c.Roles)
	}
	if _, err := v.Verify(tok, AudienceMFA); err == nil {
		t.Fatal("access token must not pass as an MFA token")
	}

	v.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := v.Verify(tok, AudienceAccess); err == nil {
		t.Fatal("expired token accepted")
	}

	other := testSigner(t).Verifier()
	if _, err := other.Verify(tok, AudienceAccess); err == nil {
		t.Fatal("token from another key accepted")
	}
}

func TestMiddleware(t *testing.T) {
	s := testSigner(t)
	v := s.Verifier()
	h := v.Middleware(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := FromContext(r.Context()); !ok {
			t.Error("claims missing from context")
		}
	}))
	admin, _, _ := s.Sign(Claims{Roles: []Role{{Name: RoleAdmin}}}, uuid.NewString(), AudienceAccess, time.Minute)
	cust, _, _ := s.Sign(Claims{Roles: []Role{{Name: RoleCustomer}}}, uuid.NewString(), AudienceAccess, time.Minute)

	for name, c := range map[string]struct {
		header string
		want   int
	}{
		"no header":  {"", 401},
		"garbage":    {"Bearer abc", 401},
		"wrong role": {"Bearer " + cust, 403},
		"admin":      {"Bearer " + admin, 200},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: want %d, got %d", name, c.want, rec.Code)
		}
	}
}
