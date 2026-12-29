package catalog

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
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
	r.Get("/v1/home", h.home)
	r.Get("/v1/search", h.search)
	r.Get("/v1/restaurants/{id}", h.restaurantPage)
	r.Get("/v1/restaurants/{id}/slots", h.slots)
	r.Get("/v1/serviceability", h.serviceability)
	r.Get("/v1/zones", h.zoneNames)
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff, auth.RoleAdmin, auth.RoleStaffCatalog, auth.RoleStaffOps))
		r.Get("/v1/restaurants/{id}/hours", h.getHours)
		r.Put("/v1/restaurants/{id}/hours", h.putHours)
		r.Put("/v1/restaurants/{id}/accepting-orders", h.setAccepting)
		r.Put("/v1/restaurants/{id}/busy", h.setBusy)
		r.Put("/v1/restaurants/{id}/pickup", h.setPickup)
		r.Put("/v1/restaurants/{id}/items/{itemID}/availability", h.setAvailable)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/restaurants", h.adminList)
		r.Get("/v1/admin/zones", h.listZones)
		r.Post("/v1/admin/zones", h.createZone)
		r.Put("/v1/admin/zones/{id}", h.updateZone)
		r.Delete("/v1/admin/zones/{id}", h.deleteZone)
		r.Put("/v1/admin/zones/{id}/pause", h.pauseZone)
		r.Put("/v1/admin/zones/{id}/delay", h.delayZone)
		r.Put("/v1/admin/zones/{id}/incident", h.zoneIncident)
	})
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

// canRun: anyone who works at this restaurant, or our staff. The kitchen can
// pause orders, set its speed and mark dishes sold out.
func canRun(r *http.Request, restaurantID uuid.UUID) bool {
	c, ok := auth.FromContext(r.Context())
	return ok && (c.Staff(auth.RoleStaffCatalog, auth.RoleStaffOps) || c.WorksAt(restaurantID))
}

// canManage: owner or manager of this restaurant, or our staff.
func canManage(r *http.Request, restaurantID uuid.UUID) bool {
	c, ok := auth.FromContext(r.Context())
	return ok && (c.Staff(auth.RoleStaffCatalog, auth.RoleStaffOps) || c.Manages(restaurantID))
}

func (h *Handler) setAccepting(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	if !canRun(r, id) {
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

// setBusy turns busy mode on (extra prep minutes for a while) or off.
func (h *Handler) setBusy(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	if !canRun(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you don't manage this restaurant")
		return
	}
	var b struct {
		ExtraMinutes int `json:"extra_minutes"`
		ForMinutes   int `json:"for_minutes"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	busy, err := h.svc.SetBusy(r.Context(), id, b.ExtraMinutes, b.ForMinutes)
	h.done(w, err, busy)
}

func (h *Handler) setAvailable(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(chi.URLParam(r, "id"))
	item, err2 := uuid.Parse(chi.URLParam(r, "itemID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id and itemID must be UUIDs")
		return
	}
	if !canRun(r, id) {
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
	case errors.Is(err, ErrInvalid):
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
	case errors.Is(err, ErrConflict):
		httpx.Fail(w, http.StatusConflict, "conflict", strings.TrimPrefix(err.Error(), ErrConflict.Error()+": "))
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
	r.Post("/internal/v1/restaurants/billing", h.billing)
}

// billing answers the ledger's settlement run (#25) for many restaurants at once.
func (h *Handler) billing(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&b); err != nil || len(b.IDs) == 0 || len(b.IDs) > 5000 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "1 to 5000 ids are required")
		return
	}
	out, err := h.svc.Billing(r.Context(), b.IDs)
	if err != nil {
		h.log.Error("catalog: billing", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not read billing details")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"restaurants": out})
}

func (h *Handler) priceCheck(w http.ResponseWriter, r *http.Request) {
	var b struct {
		RestaurantID uuid.UUID  `json:"restaurant_id"`
		Lines        []Choice   `json:"lines"`
		DeliverTo    *geo.Point `json:"deliver_to"`
		At           *time.Time `json:"at"`
		Pickup       bool       `json:"pickup"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b); err != nil || len(b.Lines) > 100 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "restaurant_id and up to 100 lines are required")
		return
	}
	for _, l := range b.Lines {
		if len(l.AddonIDs) > 50 {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "too many add-ons")
			return
		}
	}
	pc, err := h.svc.PriceLines(r.Context(), b.RestaurantID, b.Lines, b.DeliverTo, PriceWhen{At: b.At, Pickup: b.Pickup})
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
	res, err := h.svc.Nearby(r.Context(), p)
	if err != nil {
		h.log.Error("catalog: nearby", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not load restaurants")
		return
	}
	httpx.JSON(w, http.StatusOK, res)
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
	f, msg := parseFilters(q)
	if msg != "" {
		return NearbyParams{}, msg
	}
	p.Filters = f
	return p, ""
}

// parseFilters reads the list filters: min_rating, max_eta, max_cost_paise,
// veg, cuisine, diet, sort, or collection (a named set of the others).
func parseFilters(q url.Values) (Filters, string) {
	var f Filters
	if c := q.Get("collection"); c != "" {
		cf, ok := CollectionFilters(c)
		if !ok {
			return f, "unknown collection"
		}
		f = cf
	}
	if v := q.Get("min_rating"); v != "" {
		r, err := strconv.ParseFloat(v, 64)
		if err != nil || r < 0 || r > 5 {
			return f, "min_rating must be between 0 and 5"
		}
		f.MinRating = r
	}
	if v := q.Get("max_eta"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 5 || n > 180 {
			return f, "max_eta must be between 5 and 180 minutes"
		}
		f.MaxETA = n
	}
	if v := q.Get("max_cost_paise"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 100 || n > 10_000_00 {
			return f, "max_cost_paise must be between 100 and 1000000"
		}
		f.MaxCostPaise = n
	}
	if v := q.Get("veg"); v != "" {
		f.PureVeg = v == "1" || v == "true"
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("cuisine"))); v != "" {
		if len(v) > 40 {
			return f, "cuisine is too long"
		}
		f.Cuisine = v
	}
	d, ok := ParseDiet(q.Get("diet"))
	if !ok {
		return f, "unknown diet"
	}
	f.Diet = d
	if v := q.Get("sort"); v != "" {
		if !slices.Contains(SortOrders, v) {
			return f, "sort must be one of " + strings.Join(SortOrders, ", ")
		}
		f.Sort = v
	}
	return f, ""
}

// latLng reads the required lat and lng query parameters.
func latLng(q url.Values) (float64, float64, string) {
	lat, err := strconv.ParseFloat(q.Get("lat"), 64)
	if err != nil || lat < -90 || lat > 90 {
		return 0, 0, "lat must be a number between -90 and 90"
	}
	lng, err := strconv.ParseFloat(q.Get("lng"), 64)
	if err != nil || lng < -180 || lng > 180 {
		return 0, 0, "lng must be a number between -180 and 180"
	}
	return lat, lng, ""
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	lat, lng, msg := latLng(r.URL.Query())
	if msg != "" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", msg)
		return
	}
	feed, err := h.svc.Home(r.Context(), lat, lng)
	if err != nil {
		h.log.Error("catalog: home", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not load the home feed")
		return
	}
	httpx.JSON(w, http.StatusOK, feed)
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lat, lng, msg := latLng(q)
	query := strings.Join(strings.Fields(q.Get("q")), " ")
	diet, known := ParseDiet(q.Get("diet"))
	switch {
	case msg != "":
	case !known:
		msg = "unknown diet"
	case query == "" && diet.on(): // browse a diet
	case len([]rune(query)) < 2:
		msg = "q needs at least 2 letters"
	case len(query) > maxQueryLen:
		msg = "q is too long"
	}
	if msg != "" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", msg)
		return
	}
	res, err := h.svc.Search(r.Context(), lat, lng, query, diet)
	if err != nil {
		h.log.Error("catalog: search", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not search")
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// ---------- Serviceability, hours and zones (#17) ----------

// zoneNames is the public list of zones (id and name only), for the rider's
// zone choice (#24). Zones change rarely: cached 5 minutes.
func (h *Handler) zoneNames(w http.ResponseWriter, r *http.Request) {
	zs, err := h.svc.Zones(r.Context())
	if err != nil {
		h.done(w, err, nil)
		return
	}
	type zoneName struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	out := make([]zoneName, len(zs))
	for i, z := range zs {
		out[i] = zoneName{z.ID, z.Name}
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.JSON(w, http.StatusOK, map[string]any{"zones": out})
}

func (h *Handler) serviceability(w http.ResponseWriter, r *http.Request) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
	if err1 != nil || err2 != nil || !geo.Valid(lat, lng) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "lat and lng are required")
		return
	}
	z, err := h.svc.ZoneAt(r.Context(), lat, lng)
	h.done(w, err, z)
}

func (h *Handler) managedID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return uuid.Nil, false
	}
	if !canManage(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you don't manage this restaurant")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) getHours(w http.ResponseWriter, r *http.Request) {
	id, ok := h.managedID(w, r)
	if !ok {
		return
	}
	slots, err := h.svc.Hours(r.Context(), id)
	h.done(w, err, map[string]any{"hours": slots})
}

func (h *Handler) putHours(w http.ResponseWriter, r *http.Request) {
	id, ok := h.managedID(w, r)
	if !ok {
		return
	}
	var b struct {
		Hours []Slot `json:"hours"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	if b.Hours == nil {
		b.Hours = []Slot{}
	}
	h.done(w, h.svc.SetHours(r.Context(), id, b.Hours), map[string]any{"hours": b.Hours})
}

func (h *Handler) listZones(w http.ResponseWriter, r *http.Request) {
	zs, err := h.svc.Zones(r.Context())
	h.done(w, err, map[string]any{"zones": zs})
}

func (h *Handler) createZone(w http.ResponseWriter, r *http.Request) {
	var in ZoneInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.svc.CreateZone(r.Context(), in)
	if err == nil {
		httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
		return
	}
	h.done(w, err, nil)
}

func (h *Handler) zoneID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "zone not found")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) updateZone(w http.ResponseWriter, r *http.Request) {
	id, ok := h.zoneID(w, r)
	var in ZoneInput
	if !ok || !decodeJSON(w, r, &in) {
		return
	}
	h.done(w, h.svc.UpdateZone(r.Context(), id, in), map[string]any{"id": id})
}

func (h *Handler) deleteZone(w http.ResponseWriter, r *http.Request) {
	id, ok := h.zoneID(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteZone(r.Context(), id); err != nil {
		h.done(w, err, nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) pauseZone(w http.ResponseWriter, r *http.Request) {
	id, ok := h.zoneID(w, r)
	var b struct {
		Paused *bool  `json:"paused"`
		Reason string `json:"reason"`
	}
	if !ok || !decodeJSON(w, r, &b) {
		return
	}
	if b.Paused == nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "paused (true or false) is required")
		return
	}
	h.done(w, h.svc.PauseZone(r.Context(), id, *b.Paused, b.Reason), map[string]any{"id": id, "is_paused": *b.Paused})
}

func (h *Handler) delayZone(w http.ResponseWriter, r *http.Request) {
	id, ok := h.zoneID(w, r)
	var b struct {
		Minutes int    `json:"minutes"`
		Reason  string `json:"reason"`
	}
	if !ok || !decodeJSON(w, r, &b) {
		return
	}
	h.done(w, h.svc.SetZoneDelay(r.Context(), id, b.Minutes, b.Reason), map[string]any{"id": id, "delay_minutes": b.Minutes, "delay_reason": b.Reason})
}

// zoneIncident sets pause, extra minutes and extra fee together (#30).
func (h *Handler) zoneIncident(w http.ResponseWriter, r *http.Request) {
	id, ok := h.zoneID(w, r)
	var b Incident
	if !ok || !decodeJSON(w, r, &b) {
		return
	}
	h.done(w, h.svc.SetIncident(r.Context(), id, b), b)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return false
	}
	return true
}
