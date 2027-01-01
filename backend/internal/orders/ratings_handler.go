package orders

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func (h *Handler) ratingRoutes(r chi.Router) {
	// Anyone: a restaurant's published reviews (cached briefly by browsers and the CDN).
	r.Get("/v1/restaurants/{restaurantID}/reviews", h.publicReviews)
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/orders/{id}/rating", h.ratingState)
		r.Put("/v1/orders/{id}/rating", h.rate)
		r.Post("/v1/orders/{id}/tip", h.tip)
		r.Post("/v1/orders/{id}/tip-check", h.tipCheck)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff))
		r.Get("/v1/restaurants/{restaurantID}/ratings", h.restaurantRatings)
		r.Post("/v1/ratings/{id}/reply", h.answerReview)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRider))
		r.Get("/v1/rider/rating", h.riderRating)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/reviews", h.adminReviews)
		r.Post("/v1/admin/reviews/{id}/moderate", h.moderate)
		r.Get("/v1/admin/settings/ratings", h.getRatingRules)
		r.Put("/v1/admin/settings/ratings", h.putRatingRules)
	})
}

func page(r *http.Request, def, max int32) (int32, int32) {
	limit, offset := def, int32(0)
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= int(max) {
		limit = int32(n)
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && n > 0 && n <= 10000 {
		offset = int32(n)
	}
	return limit, offset
}

func (h *Handler) publicReviews(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	limit, offset := page(r, 20, 50)
	out, err := h.svc.PublicReviews(r.Context(), id, limit, offset)
	if err == nil {
		w.Header().Set("Cache-Control", "public, max-age=60")
	}
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) ratingState(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	out, err := h.svc.RatingFor(r.Context(), customerID(r), id)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) rate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in RatingInput
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Rate(r.Context(), customerID(r), id, in)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) tip(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in TipInput
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.AddTip(r.Context(), customerID(r), id, in)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) tipCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	out, err := h.svc.TipCheck(r.Context(), customerID(r), id)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) restaurantRatings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	limit, offset := page(r, 25, 100)
	out, err := h.svc.RestaurantRatings(r.Context(), c, id, limit, offset)
	h.reply(w, http.StatusOK, out, err)
}

// answerReview is the restaurant's public answer to a review.
func (h *Handler) answerReview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.Reply(r.Context(), c, id, in.Text)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) riderRating(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.RiderRatingFor(r.Context(), customerID(r))
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) adminReviews(w http.ResponseWriter, r *http.Request) {
	view := r.URL.Query().Get("view")
	if view != "" && view != "pending" && view != "hidden" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "view must be pending or hidden")
		return
	}
	limit, offset := page(r, 25, 100)
	out, err := h.svc.AdminReviews(r.Context(), view, limit, offset)
	h.reply(w, http.StatusOK, map[string]any{"reviews": out}, err)
}

func (h *Handler) moderate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Publish bool `json:"publish"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Moderate(r.Context(), customerID(r), id, in.Publish)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) getRatingRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.RatingRules(r.Context()))
}

func (h *Handler) putRatingRules(w http.ResponseWriter, r *http.Request) {
	in := h.svc.RatingRules(r.Context()) // fields left out keep their value
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SetRatingRules(r.Context(), in, customerID(r))
	h.reply(w, http.StatusOK, out, err)
}
