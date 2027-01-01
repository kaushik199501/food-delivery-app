package catalog

import (
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// AdRoutes mounts sponsored listings (#46): the tap (anyone), the owner's
// page and our team's.
func (h *Handler) AdRoutes(r chi.Router, a *Ads) {
	user := func(r *http.Request) uuid.UUID {
		c, ok := auth.FromContext(r.Context())
		if !ok {
			return uuid.Nil
		}
		id, _ := c.UserID()
		return id
	}
	r.With(h.verifier.Optional()).Post("/v1/ads/click", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Token string `json:"token"`
		}
		if !decodeJSON(w, r, &b) {
			return
		}
		if err := a.Click(r.Context(), b.Token, Visitor{UserID: user(r), Address: clientAddress(r), Agent: r.UserAgent()}); err != nil {
			h.log.Error("catalog: ad click", "err", err)
			httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// Spending the outlet's money is the owner's decision alone.
	owned := func(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
			return id, false
		}
		if c, ok := auth.FromContext(r.Context()); !ok || !c.HasScoped(auth.RoleRestaurantOwner, id) {
			httpx.Fail(w, http.StatusForbidden, "forbidden", "only the owner can do this")
			return id, false
		}
		return id, true
	}
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner))
		r.Get("/v1/restaurants/{id}/ads", func(w http.ResponseWriter, r *http.Request) {
			if id, ok := owned(w, r); ok {
				out, err := a.ForRestaurant(r.Context(), id)
				h.done(w, err, out)
			}
		})
		r.Post("/v1/restaurants/{id}/ads", func(w http.ResponseWriter, r *http.Request) {
			id, ok := owned(w, r)
			var in AdInput
			if !ok || !decodeJSON(w, r, &in) {
				return
			}
			out, err := a.Create(r.Context(), id, user(r), in)
			h.done(w, err, out)
		})
		r.Put("/v1/restaurants/{id}/ads/{adID}", func(w http.ResponseWriter, r *http.Request) {
			id, ok := owned(w, r)
			if !ok {
				return
			}
			ad, ok := adID(w, r)
			var in AdChange
			if !ok || !decodeJSON(w, r, &in) {
				return
			}
			out, err := a.Change(r.Context(), id, ad, in)
			h.done(w, err, out)
		})
	})

	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/ads", func(w http.ResponseWriter, r *http.Request) {
			p, ok := httpx.ReadPage(w, r)
			if !ok {
				return
			}
			status := r.URL.Query().Get("status")
			if status != "" && !slices.Contains([]string{"review", "running", "paused", "rejected", "stopped", "ended"}, status) {
				httpx.Fail(w, http.StatusBadRequest, "invalid_request", "unknown status")
				return
			}
			out, err := a.AdminList(r.Context(), status, int32(p.Limit), int32(p.Offset)) //nolint:gosec // ReadPage bounds both
			h.done(w, err, out)
		})
		r.Get("/v1/admin/ads/rules", func(w http.ResponseWriter, r *http.Request) {
			httpx.JSON(w, http.StatusOK, a.Rules(r.Context()))
		})
		r.Put("/v1/admin/ads/rules", func(w http.ResponseWriter, r *http.Request) {
			var in AdRules
			if !decodeJSON(w, r, &in) {
				return
			}
			h.done(w, a.SaveRules(r.Context(), in, user(r)), in)
		})
		r.Post("/v1/admin/ads/{adID}/decision", func(w http.ResponseWriter, r *http.Request) {
			ad, ok := adID(w, r)
			var b struct {
				Decision string `json:"decision"`
				Note     string `json:"note"`
			}
			if !ok || !decodeJSON(w, r, &b) {
				return
			}
			out, err := a.Decide(r.Context(), ad, user(r), b.Decision, b.Note)
			h.done(w, err, out)
		})
	})
}

func adID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "adID"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "adID must be a UUID")
	}
	return id, err == nil
}

// AdInternalRoutes lets the ledger collect finished days (guarded by the caller).
func (h *Handler) AdInternalRoutes(r chi.Router, a *Ads) {
	r.Get("/internal/v1/ads/unbilled", func(w http.ResponseWriter, r *http.Request) {
		days, err := a.Unbilled(r.Context())
		h.done(w, err, map[string]any{"days": days})
	})
	r.Post("/internal/v1/ads/billed", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Days []AdBill `json:"days"`
		}
		if !decodeJSON(w, r, &b) {
			return
		}
		if len(b.Days) == 0 || len(b.Days) > maxBilledPerAsk {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "1 to 500 days")
			return
		}
		h.done(w, a.Billed(r.Context(), b.Days), map[string]any{"billed": len(b.Days)})
	})
}
