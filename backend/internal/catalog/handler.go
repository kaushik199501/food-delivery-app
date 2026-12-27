package catalog

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

const (
	defaultRadiusM = 7000
	maxRadiusM     = 15000
	defaultLimit   = 50
	maxLimit       = 100
	maxQueryLen    = 60
)

// Handler exposes the catalog over HTTP.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the catalog HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public catalog endpoints on r. Reads are open; changes
// need the restaurant's owner or staff (or an admin).
func (h *Handler) Routes(r chi.Router) {
	r.Get("/v1/restaurants", h.listNearby)
	r.Get("/v1/restaurants/{id}", h.restaurantPage)
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantStaff, auth.RoleAdmin))
		r.Put("/v1/restaurants/{id}/accepting-orders", h.setAccepting)
		r.Put("/v1/restaurants/{id}/items/{itemID}/availability", h.setAvailable)
	})
	r.With(h.verifier.Middleware(auth.RoleAdmin)).Get("/v1/admin/restaurants", h.adminList)
}

func (h *Handler) adminList(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	rows, more, err := h.svc.AdminList(r.Context(), r.URL.Query().Get("q"), p)
	if err != nil {
		h.log.Error("catalog: admin list", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"restaurants": rows, "has_more": more})
}

// canManage: owner or staff of this restaurant, or an admin.
func canManage(r *http.Request, restaurantID uuid.UUID) bool {
	c, ok := auth.FromContext(r.Context())
	return ok && (c.Has(auth.RoleAdmin) || c.HasScoped(auth.RoleRestaurantOwner, restaurantID) || c.HasScoped(auth.RoleRestaurantStaff, restaurantID))
}

func (h *Handler) setAccepting(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	if !canManage(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you don't manage this restaurant")
		return
	}
	var b struct {
		Accepting *bool `json:"accepting"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b) != nil || b.Accepting == nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "accepting (true or false) is required")
		return
	}
	h.done(w, h.svc.SetAccepting(r.Context(), id, *b.Accepting), map[string]any{"is_accepting_orders": *b.Accepting})
}

func (h *Handler) setAvailable(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(chi.URLParam(r, "id"))
	item, err2 := uuid.Parse(chi.URLParam(r, "itemID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id and itemID must be UUIDs")
		return
	}
	if !canManage(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you don't manage this restaurant")
		return
	}
	var b struct {
		Available *bool `json:"available"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b) != nil || b.Available == nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "available (true or false) is required")
		return
	}
	h.done(w, h.svc.SetItemAvailable(r.Context(), id, item, *b.Available), map[string]any{"id": item, "is_available": *b.Available})
}

func (h *Handler) done(w http.ResponseWriter, err error, body any) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found", "not found")
	case err != nil:
		h.log.Error("catalog: update", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not save the change")
	default:
		httpx.JSON(w, http.StatusOK, body)
	}
}

// InternalRoutes mounts service-to-service endpoints (guarded by the caller).
func (h *Handler) InternalRoutes(r chi.Router) {
	r.Post("/internal/v1/price-check", h.priceCheck)
}

func (h *Handler) priceCheck(w http.ResponseWriter, r *http.Request) {
	var b struct {
		RestaurantID uuid.UUID   `json:"restaurant_id"`
		ItemIDs      []uuid.UUID `json:"item_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b); err != nil || len(b.ItemIDs) == 0 || len(b.ItemIDs) > 100 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "restaurant_id and 1 to 100 item_ids are required")
		return
	}
	pc, err := h.svc.LookupItems(r.Context(), b.RestaurantID, b.ItemIDs)
	if errors.Is(err, ErrNotFound) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "restaurant not found")
		return
	}
	if err != nil {
		h.log.Error("catalog: price check", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not check prices")
		return
	}
	httpx.JSON(w, http.StatusOK, pc)
}

func (h *Handler) listNearby(w http.ResponseWriter, r *http.Request) {
	p, msg := parseNearby(r)
	if msg != "" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", msg)
		return
	}
	rows, err := h.svc.Nearby(r.Context(), p)
	if err != nil {
		h.log.Error("catalog: nearby", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not load restaurants")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"restaurants": rows})
}

func (h *Handler) restaurantPage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	page, err := h.svc.RestaurantPage(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "restaurant not found")
		return
	}
	if err != nil {
		h.log.Error("catalog: restaurant page", "err", err, "id", id)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not load restaurant")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, page)
}

// parseNearby validates query parameters. It returns a message on bad input.
func parseNearby(r *http.Request) (NearbyParams, string) {
	q := r.URL.Query()
	lat, err := strconv.ParseFloat(q.Get("lat"), 64)
	if err != nil || lat < -90 || lat > 90 {
		return NearbyParams{}, "lat must be a number between -90 and 90"
	}
	lng, err := strconv.ParseFloat(q.Get("lng"), 64)
	if err != nil || lng < -180 || lng > 180 {
		return NearbyParams{}, "lng must be a number between -180 and 180"
	}
	p := NearbyParams{Lat: lat, Lng: lng, RadiusM: defaultRadiusM, Limit: defaultLimit}
	if v := q.Get("radius_m"); v != "" {
		rad, err := strconv.ParseFloat(v, 64)
		if err != nil || rad <= 0 || rad > maxRadiusM {
			return NearbyParams{}, "radius_m must be between 1 and 15000"
		}
		p.RadiusM = rad
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			return NearbyParams{}, "limit must be between 1 and 100"
		}
		p.Limit = int32(n)
	}
	p.Query = strings.TrimSpace(q.Get("q"))
	if len(p.Query) > maxQueryLen {
		return NearbyParams{}, "q is too long"
	}
	return p, ""
}
