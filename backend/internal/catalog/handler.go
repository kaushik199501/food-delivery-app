package catalog

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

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
	svc *Service
	log *slog.Logger
}

// NewHandler returns the catalog HTTP handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler { return &Handler{svc: svc, log: log} }

// Routes mounts the catalog endpoints on r.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/v1/restaurants", h.listNearby)
	r.Get("/v1/restaurants/{id}", h.restaurantPage)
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
