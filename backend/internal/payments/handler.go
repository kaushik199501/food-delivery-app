package payments

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments/paymentsdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler serves the wallet, the gateway's webhook and the admin screens.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the payments HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the endpoints. The webhook and the test checkout page are
// public (the webhook is signed; checkout links are unguessable).
func (h *Handler) Routes(r chi.Router) {
	r.Post("/v1/payments/webhook/{provider}", h.webhook)
	if sim, ok := h.svc.provider.(*Sim); ok {
		sim.Routes(r)
	}
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/wallet", h.wallet)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleAdmin))
		r.Get("/v1/admin/payments", h.listPayments)
		r.Get("/v1/admin/refunds", h.listRefunds)
		r.Get("/v1/admin/payments/recon", h.reconRuns)
		r.Get("/v1/admin/payments/recon/{day}", h.reconDay)
		r.Post("/v1/admin/payments/recon/{day}", h.reconRun)
	})
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	h.log.Error("payments: request failed", "err", err)
	httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	if chi.URLParam(r, "provider") != h.svc.provider.Name() {
		httpx.Fail(w, http.StatusNotFound, "not_found", "unknown provider")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body too large")
		return
	}
	ev, err := h.svc.provider.ParseWebhook(r, body)
	if errors.Is(err, ErrBadSignature) {
		httpx.Fail(w, http.StatusUnauthorized, "bad_signature", "signature does not match")
		return
	}
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := h.svc.apply(r.Context(), ev); err != nil {
		// 5xx makes the gateway retry later.
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) wallet(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	out, err := h.svc.Wallet(r.Context(), uid, before)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// Payment is one attempt as the admin sees it.
type Payment struct {
	ID                uuid.UUID  `json:"id"`
	OrderID           uuid.UUID  `json:"order_id"`
	AmountPaise       int64      `json:"amount_paise"`
	Provider          string     `json:"provider"`
	ProviderPaymentID string     `json:"provider_payment_id,omitempty"`
	Method            string     `json:"method"`
	Status            string     `json:"status"`
	FailureReason     string     `json:"failure_reason,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	CapturedAt        *time.Time `json:"captured_at,omitempty"`
}

// Refund is one refund as the admin sees it.
type Refund struct {
	ID          uuid.UUID  `json:"id"`
	OrderID     uuid.UUID  `json:"order_id"`
	AmountPaise int64      `json:"amount_paise"`
	Destination string     `json:"destination"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason"`
	Attempts    int32      `json:"attempts"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ProcessedAt *time.Time `json:"processed_at,omitempty"`
}

func page(r *http.Request) (status pgtype.Text, limit, offset int32) {
	if s := r.URL.Query().Get("status"); s != "" {
		status = pgtype.Text{String: s, Valid: true}
	}
	limit, offset = 50, 0
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = int32(n)
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && n >= 0 {
		offset = int32(n)
	}
	return
}

func (h *Handler) listPayments(w http.ResponseWriter, r *http.Request) {
	st, limit, offset := page(r)
	rows, err := h.svc.q.ListPayments(r.Context(), paymentsdb.ListPaymentsParams{Status: st, MaxRows: limit, Skip: offset})
	if err != nil {
		h.fail(w, err)
		return
	}
	out := make([]Payment, len(rows))
	for i, p := range rows {
		out[i] = Payment{ID: p.ID, OrderID: p.OrderID, AmountPaise: p.AmountPaise, Provider: p.Provider, ProviderPaymentID: p.ProviderPaymentID.String,
			Method: p.Method, Status: p.Status, FailureReason: p.FailureReason, CreatedAt: p.CreatedAt, CapturedAt: p.CapturedAt}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"payments": out})
}

func (h *Handler) listRefunds(w http.ResponseWriter, r *http.Request) {
	st, limit, offset := page(r)
	rows, err := h.svc.q.ListRefunds(r.Context(), paymentsdb.ListRefundsParams{Status: st, MaxRows: limit, Skip: offset})
	if err != nil {
		h.fail(w, err)
		return
	}
	out := make([]Refund, len(rows))
	for i, f := range rows {
		out[i] = Refund{ID: f.ID, OrderID: f.OrderID, AmountPaise: f.AmountPaise, Destination: f.Destination, Status: f.Status,
			Reason: f.Reason, Attempts: f.Attempts, LastError: f.LastError, CreatedAt: f.CreatedAt, ProcessedAt: f.ProcessedAt}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"refunds": out})
}

func (h *Handler) reconRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := h.svc.ReconRuns(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func parseDay(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, chi.URLParam(r, "day"), Kolkata)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "day must be YYYY-MM-DD")
		return d, false
	}
	return d, true
}

func (h *Handler) reconDay(w http.ResponseWriter, r *http.Request) {
	d, ok := parseDay(w, r)
	if !ok {
		return
	}
	run, err := h.svc.ReconDay(r.Context(), d)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "that day hasn't been reconciled yet")
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, run)
}

func (h *Handler) reconRun(w http.ResponseWriter, r *http.Request) {
	d, ok := parseDay(w, r)
	if !ok {
		return
	}
	if !d.Before(time.Now()) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "pick a day that has started")
		return
	}
	run, err := h.svc.Reconcile(r.Context(), d)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, run)
}
