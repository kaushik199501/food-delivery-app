package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func staffClaims(roles ...string) *Claims {
	c := &Claims{}
	for _, r := range roles {
		c.Roles = append(c.Roles, Role{Name: r})
	}
	return c
}

func TestCanUse(t *testing.T) {
	cases := []struct {
		role, method, path string
		want               bool
	}{
		{RoleAdmin, "PUT", "/v1/admin/settings/pricing", true},
		{RoleStaffOps, "PUT", "/v1/admin/settings/pricing", false},
		{RoleStaffOps, "GET", "/v1/admin/settings/pricing", false},
		{RoleStaffOps, "POST", "/v1/admin/orders/x/cancel", true},
		{RoleStaffFinance, "GET", "/v1/admin/orders", true},
		{RoleStaffFinance, "POST", "/v1/admin/orders/x/refund", false},
		{RoleStaffSupport, "POST", "/v1/admin/orders/x/refund", true},
		{RoleStaffSupport, "GET", "/v1/admin/payments", true},
		{RoleStaffSupport, "POST", "/v1/admin/payments/recon/2026-12-01", false},
		{RoleStaffFinance, "POST", "/v1/dispatch/admin/riders/abc/deposits", true},
		{RoleStaffFinance, "GET", "/v1/dispatch/admin/riders", true},
		{RoleStaffSupport, "POST", "/v1/dispatch/admin/riders/abc/deposits", false},
		{RoleStaffOps, "PUT", "/v1/admin/zones/z/incident", true},
		{RoleStaffMarketing, "PUT", "/v1/admin/zones/z/incident", false},
		{RoleStaffCatalog, "POST", "/v1/admin/applications/a/approve", true},
		{RoleStaffMarketing, "POST", "/v1/notify/admin/campaigns", true},
		{RoleStaffFinance, "GET", "/v1/ledger/admin/summary", true},
		{RoleStaffOps, "GET", "/v1/ledger/admin/summary", false},
		{RoleStaffOps, "GET", "/v1/dispatch/admin/live", true},
		{RoleStaffSupport, "GET", "/v1/admin/audit", false},
		{RoleStaffSupport, "GET", "/v1/admin/staff", false},
		{RoleStaffOps, "GET", "/v1/admin/something-new", false}, // unknown: admins only
	}
	for _, c := range cases {
		if got := staffClaims(c.role).CanUse(c.method, c.path); got != c.want {
			t.Errorf("%s %s %s = %v, want %v", c.role, c.method, c.path, got, c.want)
		}
	}
	if !staffClaims(RoleStaffOps).Staff(RoleStaffOps) || staffClaims(RoleStaffOps).Staff(RoleStaffFinance) || !staffClaims(RoleAdmin).Staff() {
		t.Fatal("Staff() wrong")
	}
	if staffClaims(RoleCustomer).IsStaff() || !staffClaims(RoleStaffMarketing).IsStaff() {
		t.Fatal("IsStaff wrong")
	}
}

type memAudit struct {
	mu      sync.Mutex
	entries []AuditEntry
}

func (m *memAudit) Record(_ context.Context, e AuditEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
}

func TestStaffMiddlewareAudits(t *testing.T) {
	s := testSigner(t)
	v := s.Verifier()
	rec := &memAudit{}
	v.Audit = rec
	var seenBody string
	h := v.Staff()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seenBody = string(b)
		w.WriteHeader(http.StatusCreated)
	}))
	token := func(role string) string {
		tok, _, err := s.Sign(Claims{App: "admin", Roles: []Role{{Name: role}}}, uuid.NewString(), AudienceAccess, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	do := func(role, method, path, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token(role))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if code := do(RoleStaffSupport, "POST", "/v1/admin/orders/o1/refund", `{"refund_paise":500,"note":"sorry","password":"x"}`); code != http.StatusCreated {
		t.Fatalf("support refund %d", code)
	}
	if seenBody == "" || !strings.Contains(seenBody, "refund_paise") {
		t.Fatalf("handler didn't get the body: %q", seenBody)
	}
	if code := do(RoleStaffSupport, "PUT", "/v1/admin/settings/pricing", `{}`); code != http.StatusForbidden {
		t.Fatalf("support settings %d", code)
	}
	if code := do(RoleStaffSupport, "GET", "/v1/admin/orders", ``); code != http.StatusCreated {
		t.Fatalf("read %d", code)
	}
	if code := do(RoleCustomer, "GET", "/v1/admin/orders", ``); code != http.StatusForbidden {
		t.Fatalf("customer %d", code)
	}
	if len(rec.entries) != 2 {
		t.Fatalf("audit entries %+v", rec.entries)
	}
	first, second := rec.entries[0], rec.entries[1]
	if first.Status != http.StatusCreated || first.Path != "/v1/admin/orders/o1/refund" || first.Roles[0] != RoleStaffSupport ||
		!strings.Contains(string(first.Body), `"password":"[hidden]"`) || !strings.Contains(string(first.Body), `"refund_paise":500`) {
		t.Fatalf("first entry %+v %s", first, first.Body)
	}
	if second.Status != http.StatusForbidden {
		t.Fatalf("refused attempt not recorded: %+v", second)
	}
}
