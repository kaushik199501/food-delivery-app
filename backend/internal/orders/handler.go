package orders

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler exposes orders over HTTP.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the orders HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public endpoints. Every one needs a valid access token.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Post("/v1/orders/quote", h.quote)
		r.Post("/v1/orders", h.place)
		r.Get("/v1/orders", h.listMine)
		r.Post("/v1/orders/{id}/cancel", h.change(StatusCancelled))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware())
		r.Get("/v1/orders/{id}", h.get)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantStaff))
		r.Get("/v1/restaurants/{restaurantID}/orders/open", h.board)
		r.Post("/v1/orders/{id}/accept", h.change(StatusAccepted))
		r.Post("/v1/orders/{id}/reject", h.change(StatusRejected))
		r.Post("/v1/orders/{id}/ready", h.change(StatusReady))
		r.Post("/v1/orders/{id}/handover", h.change(StatusPickedUp))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRider))
		r.Get("/v1/rider/orders", h.riderTrips)
		r.Post("/v1/orders/{id}/deliver", h.change(StatusDelivered))
	})
}

// InternalRoutes mounts service-to-service endpoints (guarded by the caller).
func (h *Handler) InternalRoutes(r chi.Router) {
	r.Post("/internal/v1/orders/{id}/assign", h.assign)
}

func (h *Handler) quote(w http.ResponseWriter, r *http.Request) {
	var c Cart
	if !decode(w, r, &c) {
		return
	}
	q, err := h.svc.Quote(r.Context(), c)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, q)
}

func (h *Handler) place(w http.ResponseWriter, r *http.Request) {
	var p PlaceRequest
	if !decode(w, r, &p) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	o, err := h.svc.Place(r.Context(), uid, p)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, o)
}

func (h *Handler) listMine(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	var before *time.Time
	if v := r.URL.Query().Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "before must be an RFC 3339 time")
			return
		}
		before = &t
	}
	os, err := h.svc.ListMine(r.Context(), uid, before)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	o, err := h.svc.Get(r.Context(), c, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (h *Handler) board(w http.ResponseWriter, r *http.Request) {
	rid, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	os, err := h.svc.RestaurantBoard(r.Context(), c, rid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

func (h *Handler) riderTrips(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	os, err := h.svc.RiderTrips(r.Context(), uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

type changeBody struct {
	PrepMinutes int    `json:"prep_minutes"`
	Reason      string `json:"reason"`
	OTP         string `json:"otp"`
}

func (h *Handler) change(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var b changeBody
		if r.ContentLength != 0 && !decode(w, r, &b) {
			return
		}
		c, _ := auth.FromContext(r.Context())
		o, err := h.svc.Transition(r.Context(), c, id, Change{To: to, PrepMinutes: b.PrepMinutes, Reason: b.Reason, OTP: b.OTP})
		if err != nil {
			h.fail(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, o)
	}
}

func (h *Handler) assign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		RiderID uuid.UUID `json:"rider_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.AssignRider(r.Context(), id, b.RiderID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		httpx.Fail(w, e.Status, e.Code, e.Message)
		return
	}
	h.log.Error("orders: request failed", "err", err)
	httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", name+" must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return false
	}
	return true
}
