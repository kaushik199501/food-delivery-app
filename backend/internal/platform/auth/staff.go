package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Staff roles (#30). RoleAdmin can do everything, including settings, staff
// roles and the audit log. Each staff role opens one area of the admin panel.
const (
	RoleStaffOps       = "staff_ops"       // live map, orders, riders, zones and incidents
	RoleStaffSupport   = "staff_support"   // orders, complaints, reviews, chats, customers
	RoleStaffCatalog   = "staff_catalog"   // restaurants, sign-ups, menus, banners
	RoleStaffFinance   = "staff_finance"   // payments, refunds, the ledger, payouts, rider cash
	RoleStaffMarketing = "staff_marketing" // coupons, banners, offers
)

// StaffRoles are every role that can use the admin panel.
var StaffRoles = []string{RoleAdmin, RoleStaffOps, RoleStaffSupport, RoleStaffCatalog, RoleStaffFinance, RoleStaffMarketing}

// IsStaff reports whether the user works in the admin panel at all.
func (c *Claims) IsStaff() bool { return slices.ContainsFunc(StaffRoles, c.Has) }

// Staff reports whether the user is an admin or holds one of these staff roles.
func (c *Claims) Staff(roles ...string) bool {
	return c.Has(RoleAdmin) || slices.ContainsFunc(roles, c.Has)
}

// access says which staff roles may use admin paths starting with prefix
// ("*" matches one path segment). Read lists roles that may only look.
// The first matching entry wins; a path with no entry is admins only.
type access struct {
	prefix      string
	write, read []string
}

var staffAccess = []access{
	// Admins only: rules that change money or behaviour for everyone, staff and the audit log.
	{prefix: "/v1/admin/settings"},
	{prefix: "/v1/dispatch/admin/settings"},
	{prefix: "/v1/dispatch/admin/rider-rules"},
	{prefix: "/v1/dispatch/admin/rider-levels"},
	{prefix: "/v1/admin/staff"},
	{prefix: "/v1/admin/audit"},

	{prefix: "/v1/admin/analytics", read: []string{RoleStaffOps, RoleStaffFinance, RoleStaffMarketing, RoleStaffCatalog}},
	{prefix: "/v1/admin/orders", write: []string{RoleStaffOps, RoleStaffSupport}, read: []string{RoleStaffFinance}},
	{prefix: "/v1/admin/member-plans", write: []string{RoleStaffMarketing}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/admin/referrals", write: []string{RoleStaffMarketing}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/admin/parties", write: []string{RoleStaffSupport, RoleStaffOps}, read: []string{RoleStaffFinance}},
	{prefix: "/v1/admin/gift-cards", read: []string{RoleStaffFinance, RoleStaffSupport, RoleStaffMarketing}},
	{prefix: "/v1/admin/customers", write: []string{RoleStaffSupport}, read: []string{RoleStaffFinance}},
	{prefix: "/v1/admin/tickets", write: []string{RoleStaffSupport}, read: []string{RoleStaffFinance, RoleStaffOps}},
	{prefix: "/v1/admin/reviews", write: []string{RoleStaffSupport}, read: []string{RoleStaffCatalog}},
	{prefix: "/v1/admin/users", write: []string{RoleStaffSupport}},
	{prefix: "/v1/admin/restaurant-alerts", write: []string{RoleStaffOps, RoleStaffCatalog}},
	{prefix: "/v1/admin/zones", write: []string{RoleStaffOps}, read: []string{RoleStaffCatalog, RoleStaffMarketing}},
	{prefix: "/v1/admin/restaurants", write: []string{RoleStaffCatalog}, read: []string{RoleStaffOps, RoleStaffSupport, RoleStaffMarketing, RoleStaffFinance}},
	{prefix: "/v1/admin/applications", write: []string{RoleStaffCatalog}},
	{prefix: "/v1/admin/banners", write: []string{RoleStaffMarketing, RoleStaffCatalog}},
	{prefix: "/v1/admin/ads", write: []string{RoleStaffMarketing}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/admin/coupons", write: []string{RoleStaffMarketing}, read: []string{RoleStaffSupport}},
	{prefix: "/v1/admin/payments", write: []string{RoleStaffFinance}, read: []string{RoleStaffSupport}},
	{prefix: "/v1/admin/refunds", write: []string{RoleStaffFinance}, read: []string{RoleStaffSupport}},
	{prefix: "/v1/admin/risk", write: []string{RoleStaffSupport, RoleStaffOps}, read: []string{RoleStaffFinance, RoleStaffMarketing}},
	{prefix: "/v1/dispatch/admin/risk", write: []string{RoleStaffOps}, read: []string{RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/riders/*/deposits", write: []string{RoleStaffFinance, RoleStaffOps}},
	{prefix: "/v1/dispatch/admin/riders", write: []string{RoleStaffOps}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/incentives", write: []string{RoleStaffOps}, read: []string{RoleStaffFinance}},
	{prefix: "/v1/dispatch/admin/shifts", write: []string{RoleStaffOps}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/boosts", write: []string{RoleStaffOps}, read: []string{RoleStaffFinance, RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/sos", write: []string{RoleStaffOps, RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/orders", write: []string{RoleStaffOps, RoleStaffSupport}},
	{prefix: "/v1/dispatch/admin/live", write: []string{RoleStaffOps, RoleStaffSupport}},
	{prefix: "/v1/ledger", write: []string{RoleStaffFinance}},
	{prefix: "/v1/notify/admin/support", write: []string{RoleStaffSupport}},
	{prefix: "/v1/notify/admin/messages", write: []string{RoleStaffSupport, RoleStaffMarketing}},
	{prefix: "/v1/notify/admin/campaigns", write: []string{RoleStaffMarketing}},
	{prefix: "/v1/notify/admin/audience", write: []string{RoleStaffMarketing}},
}

// CanUse reports whether the user may call this admin path with this method.
func (c *Claims) CanUse(method, path string) bool {
	if c.Has(RoleAdmin) {
		return true
	}
	for _, a := range staffAccess {
		if !hasPrefix(path, a.prefix) {
			continue
		}
		if slices.ContainsFunc(a.write, c.Has) {
			return true
		}
		return (method == http.MethodGet || method == http.MethodHead) && slices.ContainsFunc(a.read, c.Has)
	}
	return false
}

// hasPrefix matches path against prefix segment by segment ("*" is any one segment).
func hasPrefix(path, prefix string) bool {
	ps, want := strings.Split(strings.Trim(path, "/"), "/"), strings.Split(strings.Trim(prefix, "/"), "/")
	if len(ps) < len(want) {
		return false
	}
	for i, w := range want {
		if w != "*" && w != ps[i] {
			return false
		}
	}
	return true
}

// AuditEntry is one staff action, written to the audit log (#30).
type AuditEntry struct {
	At      time.Time
	ActorID uuid.UUID
	Roles   []string
	Method  string
	Path    string
	Status  int
	Body    json.RawMessage // the request, secrets removed; nil when not JSON
	IP      string
}

// Auditor stores audit entries. Set Verifier.Audit to record every change
// staff make; reads aren't recorded.
type Auditor interface {
	Record(ctx context.Context, e AuditEntry)
}

// Staff is the middleware for admin-panel routes: any staff role, then the
// path's area (CanUse). Changes are written to the audit log.
func (v *Verifier) Staff() func(http.Handler) http.Handler {
	auth := v.Middleware(StaffRoles...)
	return func(next http.Handler) http.Handler {
		return auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, _ := FromContext(r.Context())
			if !c.CanUse(r.Method, r.URL.Path) {
				unauthorized(w, http.StatusForbidden, "forbidden", "your staff role can't do this")
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}

// audited wraps a handler so a staff member's change is recorded after it runs.
func (v *Verifier) audited(c *Claims, w http.ResponseWriter, r *http.Request, next http.Handler) {
	if v.Audit == nil || !c.IsStaff() || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		next.ServeHTTP(w, r)
		return
	}
	var body json.RawMessage
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") && r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err == nil {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			body = redact(raw)
		}
	}
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(rec, r)
	id, _ := c.UserID()
	roles := make([]string, 0, len(c.Roles))
	for _, ro := range c.Roles {
		roles = append(roles, ro.Name)
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	v.Audit.Record(context.WithoutCancel(r.Context()), AuditEntry{
		At: time.Now(), ActorID: id, Roles: roles, Method: r.Method, Path: r.URL.Path, Status: rec.status, Body: body, IP: ip,
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// secretKeys are never stored in the audit log.
var secretKeys = []string{"password", "otp", "secret", "token", "account_number", "pan", "aadhaar", "ifsc"}

// redact drops secret-looking fields from a JSON object (one level deep is
// enough for our request bodies) and caps the size.
func redact(raw []byte) json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	for k := range m {
		lk := strings.ToLower(k)
		for _, s := range secretKeys {
			if lk == s || strings.HasSuffix(lk, "_"+s) {
				m[k] = json.RawMessage(`"[hidden]"`)
			}
		}
	}
	out, err := json.Marshal(m)
	if err != nil || len(out) > 8<<10 {
		return nil
	}
	return out
}
