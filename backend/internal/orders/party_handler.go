package orders

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// partyBody reads JSON and answers with what do returns.
func partyBody[T any](h *Handler, param string, do func(r *http.Request, id uuid.UUID, in T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, param)
		if !ok {
			return
		}
		var in T
		if !decode(w, r, &in) {
			return
		}
		out, err := do(r, id, in)
		h.reply(w, http.StatusOK, out, err)
	}
}

func (h *Handler) partyRoutes(r chi.Router) {
	type reasonIn struct {
		Reason string `json:"reason"`
	}
	claims := func(r *http.Request) *auth.Claims { c, _ := auth.FromContext(r.Context()); return c }

	r.Get("/v1/parties/restaurants/{restaurantID}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "restaurantID")
		if !ok {
			return
		}
		out, err := h.svc.PartyTerms(r.Context(), id)
		h.reply(w, http.StatusOK, out, err)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/parties", func(w http.ResponseWriter, r *http.Request) {
			out, err := h.svc.Parties(r.Context(), customerID(r))
			h.reply(w, http.StatusOK, map[string]any{"parties": out}, err)
		})
		r.Post("/v1/parties", func(w http.ResponseWriter, r *http.Request) {
			var in PartyRequest
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.AskParty(r.Context(), customerID(r), in)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Get("/v1/parties/{id}", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			out, err := h.svc.MyParty(r.Context(), customerID(r), id)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/parties/{id}/change", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in struct {
			Note   string `json:"note"`
			Guests int32  `json:"guests"`
		}) (any, error) {
			return h.svc.AskPartyChange(r.Context(), customerID(r), id, in.Note, in.Guests)
		}))
		r.Post("/v1/parties/{id}/pay", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in PartyPayment) (any, error) {
			return h.svc.PayParty(r.Context(), customerID(r), id, in)
		}))
		r.Post("/v1/parties/{id}/check", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "id")
			if !ok {
				return
			}
			out, err := h.svc.CheckParty(r.Context(), customerID(r), id)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/parties/{id}/cancel", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in struct {
			RefundTo string `json:"refund_to"`
		}) (any, error) {
			return h.svc.CancelMyParty(r.Context(), customerID(r), id, in.RefundTo)
		}))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff))
		r.Put("/v1/parties/restaurants/{restaurantID}", partyBody(h, "restaurantID", func(r *http.Request, id uuid.UUID, in PartySettings) (any, error) {
			return h.svc.SetPartySettings(r.Context(), claims(r), id, in)
		}))
		r.Get("/v1/parties/restaurants/{restaurantID}/list", func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r, "restaurantID")
			if !ok {
				return
			}
			out, err := h.svc.RestaurantParties(r.Context(), claims(r), id, r.URL.Query().Get("past") == "true")
			h.reply(w, http.StatusOK, map[string]any{"parties": out}, err)
		})
		r.Post("/v1/parties/{id}/quote", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in PartyAnswer) (any, error) {
			return h.svc.QuoteParty(r.Context(), claims(r), id, in)
		}))
		r.Post("/v1/parties/{id}/decline", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in reasonIn) (any, error) {
			return h.svc.DeclineParty(r.Context(), claims(r), id, in.Reason)
		}))
		r.Post("/v1/parties/{id}/call-off", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in reasonIn) (any, error) {
			return h.svc.CancelRestaurantParty(r.Context(), claims(r), id, in.Reason)
		}))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/parties", func(w http.ResponseWriter, r *http.Request) {
			p, ok := httpx.ReadPage(w, r)
			if !ok {
				return
			}
			out, err := h.svc.AdminParties(r.Context(), r.URL.Query().Get("status"), p)
			h.reply(w, http.StatusOK, out, err)
		})
		r.Post("/v1/admin/parties/{id}/cancel", partyBody(h, "id", func(r *http.Request, id uuid.UUID, in reasonIn) (any, error) {
			return h.svc.AdminCancelParty(r.Context(), id, in.Reason)
		}))
		r.Put("/v1/admin/settings/party", func(w http.ResponseWriter, r *http.Request) {
			var in PartyRules
			if !decode(w, r, &in) {
				return
			}
			out, err := h.svc.SetPartyRules(r.Context(), in, customerID(r))
			h.reply(w, http.StatusOK, out, err)
		})
	})
}
