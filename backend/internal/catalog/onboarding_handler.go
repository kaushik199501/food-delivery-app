package catalog

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// OnboardingHandler serves partner sign-up forms and the admin review queue.
type OnboardingHandler struct {
	o        *Onboarding
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewOnboardingHandler wires the onboarding endpoints.
func NewOnboardingHandler(o *Onboarding, v *auth.Verifier, log *slog.Logger) *OnboardingHandler {
	return &OnboardingHandler{o: o, verifier: v, log: log}
}

// Routes mounts the partner and admin endpoints.
func (h *OnboardingHandler) Routes(r chi.Router) {
	r.Get("/v1/partner/contract", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, CurrentContract())
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleApplicant, auth.RoleRestaurantOwner))
		r.Get("/v1/partner/application", h.mine)
		r.With(h.verifier.Middleware(auth.RoleRestaurantOwner)).Post("/v1/partner/application/another", h.another)
		r.Get("/v1/partner/application/documents/{kind}", h.myDocument)
		// Owners use the same form for another outlet; a decided one is locked.
		r.Put("/v1/partner/application", h.save)
		r.Put("/v1/partner/application/documents/{kind}", h.upload)
		r.Post("/v1/partner/application/submit", h.submit)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/applications", h.queue)
		r.Get("/v1/admin/applications/{id}", h.get)
		r.Get("/v1/admin/applications/{id}/documents/{kind}", h.adminDocument)
		r.Post("/v1/admin/applications/{id}/approve", h.approve)
		r.Post("/v1/admin/applications/{id}/request-changes", h.decide(AppChangesRequested))
		r.Post("/v1/admin/applications/{id}/reject", h.decide(AppRejected))
	})
}

func (h *OnboardingHandler) user(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	c, _ := auth.FromContext(r.Context())
	id, err := c.UserID()
	if err != nil {
		httpx.Fail(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
		return uuid.Nil, false
	}
	return id, true
}

func (h *OnboardingHandler) reply(w http.ResponseWriter, a *Application, err error) {
	var fe FieldErrors
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "invalid_form", "some details need fixing", fe)
	case errors.Is(err, ErrGrantPending):
		httpx.Fail(w, http.StatusBadGateway, "grant_pending", "the restaurant was created but the owner's access couldn't be set; press Approve again")
	case errors.Is(err, ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, ErrInvalid):
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", trimErr(err, ErrInvalid))
	case errors.Is(err, ErrConflict):
		httpx.Fail(w, http.StatusConflict, "conflict", trimErr(err, ErrConflict))
	case err != nil:
		h.log.Error("catalog: onboarding", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
	default:
		httpx.JSON(w, http.StatusOK, a)
	}
}

func trimErr(err, base error) string {
	s := err.Error()
	if p := base.Error() + ": "; len(s) > len(p) && s[:len(p)] == p {
		return s[len(p):]
	}
	return s
}

func (h *OnboardingHandler) mine(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	a, err := h.o.Mine(r.Context(), uid)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) another(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	a, err := h.o.Another(r.Context(), uid)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) save(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	var in ApplicationInput
	if !decodeJSON(w, r, &in) {
		return
	}
	a, err := h.o.Save(r.Context(), uid, in)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) upload(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxDocumentSize+1))
	if err != nil {
		h.reply(w, nil, FieldErrors{"doc_" + chi.URLParam(r, "kind"): "size"})
		return
	}
	a, err := h.o.PutDocument(r.Context(), uid, chi.URLParam(r, "kind"), r.URL.Query().Get("name"), data)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) submit(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	var b struct {
		ContractVersion string `json:"contract_version"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	a, err := h.o.Submit(r.Context(), uid, b.ContractVersion, ip)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) sendDocument(w http.ResponseWriter, r *http.Request, a *Application) {
	data, d, err := h.o.DocumentFile(r.Context(), a, chi.URLParam(r, "kind"))
	if err != nil {
		h.reply(w, nil, err)
		return
	}
	// Private files: never cached by the browser or a proxy, and shown
	// sandboxed so a crafted file can't run script.
	w.Header().Set("Content-Type", d.Type)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}

func (h *OnboardingHandler) myDocument(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.user(w, r)
	if !ok {
		return
	}
	a, err := h.o.Mine(r.Context(), uid)
	if err != nil {
		h.reply(w, nil, err)
		return
	}
	h.sendDocument(w, r, a)
}

func (h *OnboardingHandler) adminDocument(w http.ResponseWriter, r *http.Request) {
	a, ok := h.app(w, r)
	if ok {
		h.sendDocument(w, r, a)
	}
}

func (h *OnboardingHandler) app(w http.ResponseWriter, r *http.Request) (*Application, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return nil, false
	}
	a, err := h.o.Get(r.Context(), id)
	if err != nil {
		h.reply(w, nil, err)
		return nil, false
	}
	return a, true
}

var queueStatuses = map[string]bool{AppDraft: true, AppSubmitted: true, AppChangesRequested: true, AppApproved: true, AppRejected: true}

func (h *OnboardingHandler) queue(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = AppSubmitted
	}
	if !queueStatuses[status] {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "unknown status")
		return
	}
	rows, more, counts, err := h.o.Queue(r.Context(), status, p)
	if err != nil {
		h.reply(w, nil, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"applications": rows, "has_more": more, "counts": counts})
}

func (h *OnboardingHandler) get(w http.ResponseWriter, r *http.Request) {
	if a, ok := h.app(w, r); ok {
		h.reply(w, a, nil)
	}
}

func (h *OnboardingHandler) approve(w http.ResponseWriter, r *http.Request) {
	reviewer, ok := h.user(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	a, err := h.o.Approve(r.Context(), id, reviewer)
	h.reply(w, a, err)
}

func (h *OnboardingHandler) decide(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reviewer, ok := h.user(w, r)
		if !ok {
			return
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
			return
		}
		var b struct {
			Reason string `json:"reason"`
		}
		if !decodeJSON(w, r, &b) {
			return
		}
		a, err := h.o.Decide(r.Context(), id, reviewer, status, b.Reason)
		h.reply(w, a, err)
	}
}
