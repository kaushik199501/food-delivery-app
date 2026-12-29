package ledger

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler exposes balances over HTTP. The ledger is written only from
// events; there is no public endpoint that posts entries.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the ledger HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public endpoints under /v1/ledger.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRider))
		r.Get("/v1/ledger/rider", h.rider)
		h.riderPayRoutes(r)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleAdmin, auth.RoleStaffFinance))
		r.Get("/v1/ledger/restaurants/{restaurantID}", h.restaurant)
		// Settlements (#25): the restaurant's payouts, invoices and statements.
		r.Get("/v1/ledger/restaurants/{restaurantID}/payouts", h.restaurantPayouts)
		r.Get("/v1/ledger/payouts/{payoutID}/invoice.pdf", h.invoice)
		r.Get("/v1/ledger/payouts/{payoutID}/lines.csv", h.payoutLines)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/ledger/accounts", h.accounts)
		r.Get("/v1/ledger/accounts/{accountID}/postings", h.statement)
		r.Get("/v1/ledger/orders/{orderID}", h.order)
		r.Get("/v1/ledger/trial-balance", h.trial)
		r.Get("/v1/ledger/rejected-events", h.rejected)
		r.Get("/v1/ledger/admin/payouts", h.adminPayouts)
		r.Post("/v1/ledger/admin/payout-runs", h.runPayouts)
		r.Post("/v1/ledger/admin/payouts/send", h.sendPayouts)
		r.Post("/v1/ledger/admin/payouts/{payoutID}/send", h.sendPayout)
		r.Post("/v1/ledger/admin/payouts/{payoutID}/mark-paid", h.markPaid)
		r.Get("/v1/ledger/admin/summary", h.summary)
		r.Get("/v1/ledger/admin/exports/sales.csv", h.exportSales)
		r.Get("/v1/ledger/admin/exports/payouts.csv", h.exportPayouts)
		r.Get("/v1/ledger/admin/rider-payouts", h.adminRiderPayouts)
		r.Get("/v1/ledger/admin/rider-pay", h.getRiderPay)
		r.Put("/v1/ledger/admin/rider-pay", h.putRiderPay)
		r.Get("/v1/ledger/admin/finance", h.getFinance)
		r.Put("/v1/ledger/admin/finance", h.putFinance)
	})
}

func (h *Handler) rider(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	out, err := h.svc.Rider(r.Context(), id)
	h.reply(w, out, err)
}

func (h *Handler) restaurant(w http.ResponseWriter, r *http.Request) {
	id, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Restaurant(r.Context(), id)
	h.reply(w, out, err)
}

// ownerOf reads restaurantID and checks the caller may see its money: its
// owner or an admin, not every staff member.
func (h *Handler) ownerOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return uuid.Nil, false
	}
	if !canSeeMoney(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you can't see this restaurant's money")
		return uuid.Nil, false
	}
	return id, true
}

func canSeeMoney(r *http.Request, restaurantID uuid.UUID) bool {
	c, _ := auth.FromContext(r.Context())
	return c.Staff(auth.RoleStaffFinance) || c.HasScoped(auth.RoleRestaurantOwner, restaurantID)
}

func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.AllBalances(r.Context())
	h.reply(w, map[string]any{"accounts": out}, err)
}

func (h *Handler) statement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "accountID"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "accountID must be a number")
		return
	}
	var before *int64
	if v := r.URL.Query().Get("before"); v != "" {
		b, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "before must be a posting id")
			return
		}
		before = &b
	}
	out, err := h.svc.AccountStatement(r.Context(), id, before)
	h.reply(w, out, err)
}

func (h *Handler) order(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	out, err := h.svc.OrderEntries(r.Context(), id)
	h.reply(w, map[string]any{"lines": out}, err)
}

func (h *Handler) trial(w http.ResponseWriter, r *http.Request) {
	sum, err := h.svc.TrialBalance(r.Context())
	h.reply(w, map[string]any{"sum_paise": sum, "balanced": sum == 0}, err)
}

func (h *Handler) rejected(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Rejected(r.Context())
	h.reply(w, map[string]any{"events": out}, err)
}

func (h *Handler) reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			httpx.Fail(w, e.Status, e.Code, e.Message)
			return
		}
		h.log.Error("ledger: request failed", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", name+" must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}
