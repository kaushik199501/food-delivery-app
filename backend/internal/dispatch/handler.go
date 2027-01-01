package dispatch

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler exposes dispatch over HTTP.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the dispatch HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public endpoints. All of them live under /v1/dispatch so
// a path-based proxy can send them here.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRider))
		r.Get("/v1/dispatch/rider", h.home)
		r.Post("/v1/dispatch/rider/online", h.online)
		r.Post("/v1/dispatch/rider/offline", h.offline)
		r.Get("/v1/dispatch/rider/offers", h.offers)
		r.Post("/v1/dispatch/rider/offers/{orderID}/accept", h.accept)
		r.Post("/v1/dispatch/rider/offers/{orderID}/decline", h.decline)
		r.Get("/v1/dispatch/rider/trips", h.trips)
		r.Get("/v1/dispatch/rider/trip", h.currentTrip)
		// #24 rider operations
		r.Get("/v1/dispatch/rider/profile", h.profile)
		r.Put("/v1/dispatch/rider/profile/kyc", h.submitKYC)
		r.Put("/v1/dispatch/rider/profile/zone", h.setZone)
		r.Get("/v1/dispatch/rider/cash", h.cash)
		r.Get("/v1/dispatch/rider/incentives", h.riderIncentives)
		r.Get("/v1/dispatch/rider/weeks", h.weeks)
		r.Get("/v1/dispatch/rider/shifts", h.riderShifts)
		r.Post("/v1/dispatch/rider/shifts/{id}/book", h.bookShift)
		r.Post("/v1/dispatch/rider/shifts/{id}/cancel", h.cancelBooking)
		r.Get("/v1/dispatch/rider/level", h.riderLevel)
		r.Get("/v1/dispatch/rider/help", h.help)
		r.Post("/v1/dispatch/rider/sos", h.sos)
		r.Get("/v1/dispatch/rider/trips/{orderID}/unreachable", h.unreachableState)
		r.Post("/v1/dispatch/rider/trips/{orderID}/unreachable", h.startUnreachable)
		r.Post("/v1/dispatch/rider/trips/{orderID}/unreachable/call", h.unreachableCall)
		r.Post("/v1/dispatch/rider/trips/{orderID}/unreachable/close", h.closeUnreachable)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/dispatch/admin/settings", h.getSettings)
		r.Put("/v1/dispatch/admin/settings", h.putSettings)
		r.Get("/v1/dispatch/admin/rider-rules", h.getRiderRules)
		r.Put("/v1/dispatch/admin/rider-rules", h.putRiderRules)
		r.Get("/v1/dispatch/admin/rider-levels", h.getLevelRules)
		r.Put("/v1/dispatch/admin/rider-levels", h.putLevelRules)
		r.Get("/v1/dispatch/admin/riders", h.adminRiders)
		h.riskRoutes(r)
		r.Post("/v1/dispatch/admin/riders/{riderID}/deposits", h.recordDeposit)
		r.Get("/v1/dispatch/admin/riders/{riderID}/cash", h.adminRiderCash)
		r.Get("/v1/dispatch/admin/incentives", h.listIncentives)
		r.Post("/v1/dispatch/admin/incentives", h.createIncentive)
		r.Put("/v1/dispatch/admin/incentives/{id}", h.updateIncentive)
		r.Get("/v1/dispatch/admin/shifts", h.adminShifts)
		r.Post("/v1/dispatch/admin/shifts", h.createShifts)
		r.Get("/v1/dispatch/admin/shifts/{id}/riders", h.shiftRiders)
		r.Post("/v1/dispatch/admin/shifts/{id}/cancel", h.cancelShift)
		r.Get("/v1/dispatch/admin/boosts", h.boosts)
		r.Post("/v1/dispatch/admin/boosts", h.startBoost)
		r.Delete("/v1/dispatch/admin/boosts", h.stopBoost)
		r.Get("/v1/dispatch/admin/sos", h.listSOS)
		r.Post("/v1/dispatch/admin/sos/{id}/resolve", h.resolveSOS)
		r.Get("/v1/dispatch/admin/orders/{orderID}/doorstep-photo", h.doorstepPhoto)
		r.Post("/v1/dispatch/admin/orders/{orderID}/reassign", h.reassign)
		r.Get("/v1/dispatch/admin/live", h.live)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware())
		r.Get("/v1/dispatch/orders/{orderID}/rider", h.position)
	})
}

// InternalRoutes mounts service-to-service endpoints (guarded by the caller).
func (h *Handler) InternalRoutes(r chi.Router) {
	r.Get("/internal/v1/trips/{orderID}", h.trip)
	r.Post("/internal/v1/riders/banks", h.riderBanks) // #52
}

func (h *Handler) trip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	out, err := h.svc.TripFor(r.Context(), id)
	h.reply(w, out, err)
}

func rider(r *http.Request) uuid.UUID {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	return id
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Settings(r.Context()))
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var v Settings
	if !decode(w, r, &v) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	if err := h.svc.SetSettings(r.Context(), v, uid); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, h.svc.Settings(r.Context()))
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Home(r.Context(), rider(r))
	h.reply(w, out, err)
}

type location struct {
	Lat    float64 `json:"lat"`
	Lng    float64 `json:"lng"`
	Mocked bool    `json:"mocked"` // the phone says a fake GPS app made this up
}

func (h *Handler) online(w http.ResponseWriter, r *http.Request) {
	var b location
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.Report(r.Context(), rider(r), b.Lat, b.Lng, b.Mocked)
	h.reply(w, out, err)
}

func (h *Handler) offline(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.GoOffline(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) offers(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Offers(r.Context(), rider(r))
	h.reply(w, map[string]any{"offers": out}, err)
}

func (h *Handler) accept(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	out, err := h.svc.Accept(r.Context(), rider(r), id)
	h.reply(w, out, err)
}

func (h *Handler) decline(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	if err := h.svc.Decline(r.Context(), rider(r), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) currentTrip(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CurrentTrip(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) trips(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Trips(r.Context(), rider(r))
	h.reply(w, map[string]any{"trips": out}, err)
}

func (h *Handler) position(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	v := Viewer{
		Admin:        c.Staff(auth.RoleStaffOps, auth.RoleStaffSupport),
		RestaurantOK: c.WorksAt,
	}
	if c.Has(auth.RoleCustomer) {
		v.CustomerID, _ = c.UserID()
	}
	out, err := h.svc.PositionFor(r.Context(), v, id)
	h.reply(w, out, err)
}

func (h *Handler) reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		if e.Fields != nil {
			httpx.FailFields(w, e.Status, e.Code, e.Message, e.Fields)
			return
		}
		httpx.Fail(w, e.Status, e.Code, e.Message)
		return
	}
	h.log.Error("dispatch: request failed", "err", err)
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
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return false
	}
	return true
}
