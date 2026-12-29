package orders

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// posRoutes mounts the owner's setup page and the partner API (#48).
func (h *Handler) posRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner))
		owner := func(f func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				if id, ok := pathID(w, r, "restaurantID"); ok {
					c, _ := auth.FromContext(r.Context())
					w.Header().Set("Cache-Control", "no-store") // secrets
					f(w, r, c, id)
				}
			}
		}
		r.Get("/v1/restaurants/{restaurantID}/pos", owner(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID) {
			out, err := h.svc.PosSetupFor(r.Context(), c, id)
			h.reply(w, http.StatusOK, out, err)
		}))
		r.Post("/v1/restaurants/{restaurantID}/pos/keys", owner(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID) {
			var in struct {
				Name string `json:"name"`
			}
			if !decode(w, r, &in) {
				return
			}
			k, key, err := h.svc.CreatePosKey(r.Context(), c, id, in.Name)
			h.reply(w, http.StatusCreated, map[string]any{"key": k, "secret": key}, err)
		}))
		r.Delete("/v1/restaurants/{restaurantID}/pos/keys/{keyID}", owner(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID) {
			key, ok := pathID(w, r, "keyID")
			if !ok {
				return
			}
			if err := h.svc.RevokePosKey(r.Context(), c, id, key); err != nil {
				h.fail(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		r.Put("/v1/restaurants/{restaurantID}/pos/webhook", owner(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID) {
			var in struct {
				URL       string `json:"url"`
				NewSecret bool   `json:"new_secret"`
			}
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SavePosWebhook(r.Context(), c, id, in.URL, in.NewSecret)
			h.reply(w, http.StatusOK, out, err)
		}))
		r.Post("/v1/restaurants/{restaurantID}/pos/webhook/test", owner(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, id uuid.UUID) {
			if err := h.svc.TestPosWebhook(r.Context(), c, id); err != nil {
				h.fail(w, err)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		}))
	})

	till := func(f func(w http.ResponseWriter, r *http.Request, c *auth.Claims, restaurant uuid.UUID)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			c, restaurant, err := h.svc.posClaims(r.Context(), key)
			if err != nil {
				h.fail(w, err)
				return
			}
			f(w, r, c, restaurant)
		}
	}
	r.Get("/v1/pos/orders", till(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, restaurant uuid.UUID) {
		out, err := h.svc.PosBoard(r.Context(), c, restaurant)
		h.reply(w, http.StatusOK, map[string]any{"orders": out}, err)
	}))
	r.Get("/v1/pos/orders/{id}", till(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, restaurant uuid.UUID) {
		if id, ok := pathID(w, r, "id"); ok {
			out, err := h.svc.PosOrderByID(r.Context(), c, restaurant, id)
			h.reply(w, http.StatusOK, out, err)
		}
	}))
	r.Post("/v1/pos/orders/{id}/status", till(func(w http.ResponseWriter, r *http.Request, c *auth.Claims, restaurant uuid.UUID) {
		id, ok := pathID(w, r, "id")
		var in PosStatus
		if !ok || !decode(w, r, &in) {
			return
		}
		out, err := h.svc.PosChange(r.Context(), c, restaurant, id, in)
		h.reply(w, http.StatusOK, out, err)
	}))
	// The catalog checks and answers these; its words go back unchanged.
	forward := func(what string) http.HandlerFunc {
		return till(func(w http.ResponseWriter, r *http.Request, _ *auth.Claims, restaurant uuid.UUID) {
			body, err := readAll(http.MaxBytesReader(w, r.Body, maxPosBody), maxPosBody)
			if err != nil {
				httpx.Fail(w, http.StatusRequestEntityTooLarge, "too_large", "the body can be up to 2 MB")
				return
			}
			status, out, err := h.svc.pos.PosForward(r.Context(), r.Method, restaurant, what, body)
			if err != nil {
				h.fail(w, err)
				return
			}
			if r.Method == http.MethodPut {
				h.svc.forgetPosCodes(restaurant)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write(out)
		})
	}
	r.Get("/v1/pos/menu", forward("menu"))
	r.Put("/v1/pos/menu", forward("menu"))
	r.Post("/v1/pos/stock", forward("stock"))
	r.Post("/v1/pos/store", forward("store"))
}
