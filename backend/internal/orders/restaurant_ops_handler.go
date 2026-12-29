package orders

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func (h *Handler) opsRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff, auth.RoleAdmin, auth.RoleStaffOps, auth.RoleStaffCatalog))
		r.Get("/v1/restaurants/{restaurantID}/ops", h.restaurantOps)
		r.Get("/v1/restaurants/{restaurantID}/sales", h.sales)
		r.Get("/v1/restaurants/{restaurantID}/insights", h.insights)
	})
	r.With(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager)).Get("/v1/sales", h.salesAcross)
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/restaurant-alerts", h.alerts)
		r.Post("/v1/admin/restaurant-alerts/{id}/resolve", h.resolveAlert)
		r.Get("/v1/admin/settings/restaurant-ops", h.getOpsRules)
		r.Put("/v1/admin/settings/restaurant-ops", h.putOpsRules)
	})
}

func (h *Handler) restaurantOps(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.RestaurantOps(r.Context(), c, id)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) sales(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	days, ok := daysParam(w, r)
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.SalesFor(r.Context(), c, id, days, time.Now())
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) insights(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	days, ok := daysParam(w, r)
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.InsightsFor(r.Context(), c, id, days, time.Now())
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) salesAcross(w http.ResponseWriter, r *http.Request) {
	days, ok := daysParam(w, r)
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.SalesAcross(r.Context(), c, days, time.Now())
	h.reply(w, http.StatusOK, out, err)
}

func daysParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("days")
	if v == "" {
		return 7, true
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid", "days must be a number")
	}
	return n, err == nil
}

func (h *Handler) alerts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.OpenAlerts(r.Context())
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) resolveAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.Fail(w, http.StatusNotFound, "not_found", "alert not found")
		return
	}
	if err := h.svc.ResolveAlert(r.Context(), id, customerID(r)); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getOpsRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.OpsRules(r.Context()))
}

func (h *Handler) putOpsRules(w http.ResponseWriter, r *http.Request) {
	in := h.svc.OpsRules(r.Context()) // fields left out keep their value
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SetOpsRules(r.Context(), in, customerID(r))
	h.reply(w, http.StatusOK, out, err)
}
