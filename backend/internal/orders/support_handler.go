package orders

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

const maxTicketUpload = 32 << 20 // three phone photos and the form

func (h *Handler) supportRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/orders/{id}/help", h.help)
		r.Post("/v1/orders/{id}/tickets", h.openTicket)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware())
		r.Get("/v1/tickets/{ticketID}", h.getTicket)
		r.Get("/v1/tickets/{ticketID}/photos/{n}", h.ticketPhoto)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff))
		r.Get("/v1/restaurants/{restaurantID}/tickets", h.restaurantTickets)
		r.Post("/v1/tickets/{ticketID}/respond", h.respondTicket)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/tickets", h.adminTickets)
		r.Post("/v1/admin/tickets/{ticketID}/decide", h.decideTicket)
		r.Post("/v1/admin/tickets/{ticketID}/dispute", h.settleDispute)
		r.Get("/v1/admin/settings/support", h.getSupportRules)
		r.Put("/v1/admin/settings/support", h.putSupportRules)
	})
}

func (h *Handler) help(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	out, err := h.svc.HelpFor(r.Context(), customerID(r), id)
	h.reply(w, http.StatusOK, out, err)
}

// openTicket takes multipart: "ticket" (JSON TicketInput) and up to three "photo" files.
func (h *Handler) openTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxTicketUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send the form as multipart, photos up to 10 MB each")
		return
	}
	var in TicketInput
	if err := json.Unmarshal([]byte(r.FormValue("ticket")), &in); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "ticket must be JSON")
		return
	}
	var photos [][]byte
	for _, fh := range r.MultipartForm.File["photo"] {
		if len(photos) >= maxTicketPhotos {
			break
		}
		if fh.Size > 10<<20 {
			h.fail(w, errBadTicketPhoto)
			return
		}
		f, err := fh.Open()
		if err != nil {
			h.fail(w, errBadTicketPhoto)
			return
		}
		b, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			h.fail(w, errBadTicketPhoto)
			return
		}
		photos = append(photos, b)
	}
	out, err := h.svc.OpenTicket(r.Context(), customerID(r), id, in, photos)
	h.reply(w, http.StatusCreated, out, err)
}

func (h *Handler) getTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "ticketID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.GetTicket(r.Context(), c, id)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) ticketPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "ticketID")
	if !ok {
		return
	}
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "n must be a number")
		return
	}
	c, _ := auth.FromContext(r.Context())
	b, err := h.svc.TicketPhoto(r.Context(), c, id, n)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

func (h *Handler) restaurantTickets(w http.ResponseWriter, r *http.Request) {
	rid, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	ts, pending, err := h.svc.RestaurantTickets(r.Context(), c, rid, int32(p.Limit+1), int32(p.Offset))
	if err != nil {
		h.fail(w, err)
		return
	}
	more := len(ts) > p.Limit
	if more {
		ts = ts[:p.Limit]
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"tickets": ts, "has_more": more, "awaiting_answer": pending})
}

func (h *Handler) respondTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "ticketID")
	if !ok {
		return
	}
	var b struct {
		Accept bool   `json:"accept"`
		Note   string `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	out, err := h.svc.RespondToTicket(r.Context(), c, id, b.Accept, b.Note)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) adminTickets(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	ts, err := h.svc.AdminTickets(r.Context(), r.URL.Query().Get("view"), int32(p.Limit+1), int32(p.Offset))
	if err != nil {
		h.fail(w, err)
		return
	}
	more := len(ts) > p.Limit
	if more {
		ts = ts[:p.Limit]
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"tickets": ts, "has_more": more})
}

func (h *Handler) decideTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "ticketID")
	if !ok {
		return
	}
	var d Decision
	if !decode(w, r, &d) {
		return
	}
	out, err := h.svc.DecideTicket(r.Context(), customerID(r), id, d)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) settleDispute(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "ticketID")
	if !ok {
		return
	}
	var b struct {
		Waive bool   `json:"waive"`
		Note  string `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.SettleDispute(r.Context(), id, b.Waive, b.Note)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) getSupportRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.SupportRules(r.Context()))
}

func (h *Handler) putSupportRules(w http.ResponseWriter, r *http.Request) {
	g := h.svc.SupportRules(r.Context()) // a form may send only some fields
	if !decode(w, r, &g) {
		return
	}
	out, err := h.svc.SetSupportRules(r.Context(), g, customerID(r))
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, status, v)
}
