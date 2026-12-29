package identity

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler exposes the identity flows over HTTP.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler returns the identity HTTP handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler { return &Handler{svc: svc, log: log} }

// Routes mounts the auth endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/v1/auth", func(r chi.Router) {
		r.Post("/otp/request", h.otpRequest)
		r.Post("/otp/verify", h.otpVerify)
		r.Post("/signup", h.signup)
		r.Post("/partner/signup", h.partnerSignup)
		r.Post("/invites/look", h.lookInvite)
		r.Post("/invites/accept", h.acceptInvite)
		r.Post("/login", h.staffLogin)
		r.Post("/totp/setup", h.totpSetup)
		r.Post("/totp/confirm", h.totpConfirm)
		r.Post("/totp/verify", h.totpVerify)
		r.Post("/refresh", h.refresh)
		r.Post("/logout", h.logout)
	})
	r.With(h.svc.verify.Middleware()).Get("/v1/me", h.me)
	r.Group(func(r chi.Router) {
		r.Use(h.svc.verify.Middleware(auth.RoleCustomer))
		r.Get("/v1/me/addresses", h.listAddresses)
		r.Post("/v1/me/addresses", h.createAddress)
		r.Post("/v1/me/addresses/check", h.checkAddress)
		r.Put("/v1/me/addresses/{id}", h.updateAddress)
		r.Delete("/v1/me/addresses/{id}", h.deleteAddress)
		r.Put("/v1/me/addresses/{id}/default", h.defaultAddress)
		r.Get("/v1/places/reverse", h.reversePlace)
	})
	// Restaurant teams (#44): owners only.
	r.Group(func(r chi.Router) {
		r.Use(h.svc.verify.Middleware(auth.RoleRestaurantOwner))
		r.Get("/v1/team", h.team)
		r.Post("/v1/team/invites", h.invite)
		r.Delete("/v1/team/invites/{id}", h.cancelInvite)
		r.Put("/v1/team/{id}", h.setTeamRoles)
	})
	// Privacy (#31): anyone signed in can download their data; customers can
	// delete their account themselves.
	r.Group(func(r chi.Router) {
		r.Use(h.svc.verify.Middleware())
		r.Get("/v1/me/data", h.myData)
		r.Post("/v1/me/delete", h.deleteAccount)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.svc.verify.Staff())
		r.Get("/v1/admin/users", h.adminUsers)
		r.Put("/v1/admin/users/{id}/status", h.setStatus)
		r.Get("/v1/admin/staff", h.listStaff)
		r.Post("/v1/admin/staff", h.createStaff)
		r.Put("/v1/admin/staff/{id}/roles", h.setStaffRoles)
		r.Get("/v1/admin/audit", h.auditLog)
		r.Get("/v1/admin/breaches", h.listBreaches)
		r.Post("/v1/admin/breaches", h.saveBreach)
		r.Put("/v1/admin/breaches/{id}", h.saveBreach)
	})
}

func (h *Handler) listStaff(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListStaff(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"staff": out})
}

func (h *Handler) createStaff(w http.ResponseWriter, r *http.Request) {
	var in NewStaff
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.CreateStaff(r.Context(), in)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // carries a password
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) setStaffRoles(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	var body struct {
		Roles []string `json:"roles"`
	}
	if !decode(w, r, &body) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	me, _ := c.UserID()
	if err := h.svc.SetStaffRoles(r.Context(), me, id, body.Roles); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) auditLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var actor *uuid.UUID
	if v := q.Get("actor_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "actor_id must be a UUID")
			return
		}
		actor = &id
	}
	before, _ := strconv.ParseInt(q.Get("before_id"), 10, 64)
	limit := int32(50)
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = int32(n)
	}
	out, err := h.svc.AuditLog(r.Context(), actor, before, limit)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"events": out})
}

var knownRoles = map[string]bool{auth.RoleCustomer: true, auth.RoleRider: true, auth.RoleRestaurantOwner: true, auth.RoleRestaurantManager: true, auth.RoleRestaurantStaff: true, auth.RoleApplicant: true, auth.RoleAdmin: true,
	auth.RoleStaffOps: true, auth.RoleStaffSupport: true, auth.RoleStaffCatalog: true, auth.RoleStaffFinance: true, auth.RoleStaffMarketing: true}

// InternalRoutes are for other services only (shared key, never public).
func (h *Handler) InternalRoutes(r chi.Router, key string) {
	r.With(auth.InternalOnly(key)).Post("/internal/v1/users/{id}/grant-owner", h.grantOwner)
	r.With(auth.InternalOnly(key)).Post("/internal/v1/users/contacts", h.contacts)
	r.With(auth.InternalOnly(key)).Post("/internal/v1/users/cards", h.cards)
	r.With(auth.InternalOnly(key)).Put("/internal/v1/users/{id}/blocked", h.setBlocked)
}

// contacts gives the notification service phone numbers and emails (#26).
func (h *Handler) contacts(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if !decode(w, r, &b) {
		return
	}
	if len(b.IDs) == 0 || len(b.IDs) > 1000 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "1 to 1000 ids are required")
		return
	}
	out, err := h.svc.Contacts(r.Context(), b.IDs)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"users": out})
}

func (h *Handler) partnerSignup(w http.ResponseWriter, r *http.Request) {
	var b PartnerSignup
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.SignupPartner(r.Context(), b, clientIP(r)); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"status": "created"})
}

func (h *Handler) grantOwner(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "bad user id")
		return
	}
	var b struct {
		RestaurantID uuid.UUID `json:"restaurant_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.RestaurantID == uuid.Nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "restaurant_id is required")
		return
	}
	if err := h.svc.GrantOwner(r.Context(), id, b.RestaurantID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) adminUsers(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	role := r.URL.Query().Get("role")
	if role != "" && !knownRoles[role] {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "unknown role")
		return
	}
	users, more, err := h.svc.AdminUsers(r.Context(), role, r.URL.Query().Get("q"), p)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"users": users, "has_more": more})
}

func (h *Handler) setStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	c, _ := auth.FromContext(r.Context())
	if me, _ := c.UserID(); me == id {
		httpx.Fail(w, http.StatusConflict, "own_account", "you can't disable your own account")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.SetUserStatus(r.Context(), id, body.Status); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": body.Status})
}

type otpRequestBody struct {
	Phone string `json:"phone"`
	App   string `json:"app"`
}

func (h *Handler) otpRequest(w http.ResponseWriter, r *http.Request) {
	var b otpRequestBody
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.RequestOTP(r.Context(), b.Phone, b.App, clientIP(r)); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) otpVerify(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
		App   string `json:"app"`
	}
	if !decode(w, r, &b) {
		return
	}
	res, err := h.svc.VerifyOTP(r.Context(), b.Phone, b.Code, b.App)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) signup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		SignupToken string `json:"signup_token"`
		FullName    string `json:"full_name"`
		DateOfBirth string `json:"date_of_birth"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, err := h.svc.SignupCustomer(r.Context(), b.SignupToken, b.FullName, b.DateOfBirth)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, LoginResult{Status: "ok", Tokens: t})
}

func (h *Handler) staffLogin(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		App      string `json:"app"`
	}
	if !decode(w, r, &b) {
		return
	}
	res, err := h.svc.StaffLogin(r.Context(), b.Email, b.Password, b.App)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

type mfaBody struct {
	MFAToken string `json:"mfa_token"`
	Code     string `json:"code"`
}

func (h *Handler) totpSetup(w http.ResponseWriter, r *http.Request) {
	var b mfaBody
	if !decode(w, r, &b) {
		return
	}
	e, err := h.svc.StartTOTPSetup(r.Context(), b.MFAToken)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, e)
}

func (h *Handler) totpConfirm(w http.ResponseWriter, r *http.Request) {
	var b mfaBody
	if !decode(w, r, &b) {
		return
	}
	t, err := h.svc.ConfirmTOTPSetup(r.Context(), b.MFAToken, b.Code)
	h.tokens(w, t, err)
}

func (h *Handler) totpVerify(w http.ResponseWriter, r *http.Request) {
	var b mfaBody
	if !decode(w, r, &b) {
		return
	}
	t, err := h.svc.VerifyTOTP(r.Context(), b.MFAToken, b.Code)
	h.tokens(w, t, err)
}

type refreshBody struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var b refreshBody
	if !decode(w, r, &b) {
		return
	}
	t, err := h.svc.Refresh(r.Context(), b.RefreshToken)
	h.tokens(w, t, err)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	var b refreshBody
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.Logout(r.Context(), b.RefreshToken); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	id, err := c.UserID()
	if err != nil {
		h.fail(w, errInvalidToken)
		return
	}
	u, err := h.svc.Me(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, u)
}

func (h *Handler) tokens(w http.ResponseWriter, t *Tokens, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, LoginResult{Status: "ok", Tokens: t})
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		httpx.Fail(w, e.Status, e.Code, e.Message)
		return
	}
	h.log.Error("identity: request failed", "err", err)
	httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
}

// decode reads a small JSON body, rejecting unknown fields.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return false
	}
	return true
}

// clientIP uses RemoteAddr, which chi's RealIP middleware sets from the load
// balancer's X-Forwarded-For header.
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// ---------- Saved addresses ----------

func (h *Handler) userID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	c, _ := auth.FromContext(r.Context())
	id, err := c.UserID()
	if err != nil {
		h.fail(w, errInvalidToken)
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) addressID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, errAddressNotFound)
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) listAddresses(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Addresses(r.Context(), uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"addresses": out})
}

func (h *Handler) createAddress(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(w, r)
	var in AddressInput
	if !ok || !decode(w, r, &in) {
		return
	}
	a, err := h.svc.CreateAddress(r.Context(), uid, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, a)
}

func (h *Handler) checkAddress(w http.ResponseWriter, r *http.Request) {
	var in AddressInput
	if !decode(w, r, &in) {
		return
	}
	res, err := h.svc.CheckAddress(r.Context(), in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) updateAddress(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(w, r)
	if !ok {
		return
	}
	id, ok := h.addressID(w, r)
	var in AddressInput
	if !ok || !decode(w, r, &in) {
		return
	}
	a, err := h.svc.UpdateAddress(r.Context(), uid, id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, a)
}

func (h *Handler) deleteAddress(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(w, r)
	if !ok {
		return
	}
	id, ok := h.addressID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteAddress(r.Context(), uid, id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) defaultAddress(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(w, r)
	if !ok {
		return
	}
	id, ok := h.addressID(w, r)
	if !ok {
		return
	}
	if err := h.svc.SetDefaultAddress(r.Context(), uid, id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) reversePlace(w http.ResponseWriter, r *http.Request) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
	if err1 != nil || err2 != nil {
		h.fail(w, invalid("lat and lng are required"))
		return
	}
	p, err := h.svc.ReversePlace(r.Context(), lat, lng)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"place": p})
}

// ---------- privacy (#31) ----------

func (h *Handler) myData(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	d, err := h.svc.MyData(r.Context(), c)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, d)
}

func (h *Handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	var d Deletion
	if !decode(w, r, &d) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	if err := h.svc.DeleteAccount(r.Context(), c, d); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listBreaches(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Breaches(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"breaches": list, "data_kinds": BreachDataKinds})
}

func (h *Handler) saveBreach(w http.ResponseWriter, r *http.Request) {
	var in BreachInput
	if !decode(w, r, &in) {
		return
	}
	var id *uuid.UUID
	if raw := chi.URLParam(r, "id"); raw != "" {
		v, err := uuid.Parse(raw)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "no such breach")
			return
		}
		id = &v
	}
	by, ok := h.userID(w, r)
	if !ok {
		return
	}
	b, err := h.svc.SaveBreach(r.Context(), id, in, by)
	if err != nil {
		h.fail(w, err)
		return
	}
	status := http.StatusOK
	if id == nil {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, b)
}
