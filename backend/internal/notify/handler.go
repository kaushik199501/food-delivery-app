package notify

import (
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler serves the notification API under /v1/notify.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/v1/notify/unsubscribe", h.unsubscribe)
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer, auth.RoleRider))
		r.Post("/v1/notify/devices", h.registerDevice)
		r.Post("/v1/notify/devices/forget", h.forgetDevice)
		r.Get("/v1/notify/preferences", h.getPrefs)
		r.Put("/v1/notify/preferences", h.putPrefs)
		r.Post("/v1/notify/calls", h.call)
		r.Get("/v1/notify/my-data", h.myData)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer, auth.RoleRider, auth.RoleAdmin, auth.RoleStaffSupport))
		r.Get("/v1/notify/chat/{thread}", h.readChat)
		r.Post("/v1/notify/chat/{thread}", h.postChat)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/notify/admin/support", h.inbox)
		r.Post("/v1/notify/admin/support/{thread}/close", h.closeSupport)
		r.Get("/v1/notify/admin/campaigns", h.campaigns)
		r.Post("/v1/notify/admin/campaigns", h.startCampaign)
		r.Get("/v1/notify/admin/audience", h.audience)
		r.Get("/v1/notify/admin/messages", h.messages)
	})
}

func caller(r *http.Request) Caller {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	return Caller{ID: id, IsRider: c.Has(auth.RoleRider), IsAdmin: c.Staff(auth.RoleStaffSupport)}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(v); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send JSON")
		return false
	}
	return true
}

func (h *Handler) reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			httpx.Fail(w, e.Status, e.Code, e.Message)
			return
		}
		h.log.Error("notify: request failed", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
		return
	}
	httpx.JSON(w, status, v)
}

func (h *Handler) registerDevice(w http.ResponseWriter, r *http.Request) {
	var d Device
	if !decode(w, r, &d) {
		return
	}
	err := h.svc.RegisterDevice(r.Context(), caller(r).ID, d)
	h.reply(w, http.StatusOK, map[string]string{"status": "registered"}, err)
}

func (h *Handler) forgetDevice(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &b) {
		return
	}
	err := h.svc.ForgetDevice(r.Context(), caller(r).ID, b.Token)
	h.reply(w, http.StatusOK, map[string]string{"status": "forgotten"}, err)
}

func (h *Handler) getPrefs(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.GetPreferences(r.Context(), caller(r).ID))
}

func (h *Handler) putPrefs(w http.ResponseWriter, r *http.Request) {
	p := h.svc.GetPreferences(r.Context(), caller(r).ID)
	if !decode(w, r, &p) {
		return
	}
	out, err := h.svc.SavePreferences(r.Context(), caller(r).ID, p)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) call(w http.ResponseWriter, r *http.Request) {
	var b struct {
		OrderID uuid.UUID `json:"order_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.StartCall(r.Context(), caller(r), b.OrderID)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) readChat(w http.ResponseWriter, r *http.Request) {
	var after int64
	if v := r.URL.Query().Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "after is a message id")
			return
		}
		after = n
	}
	out, err := h.svc.ReadThread(r.Context(), caller(r), threadParam(r), after)
	h.reply(w, http.StatusOK, out, err)
}

func (h *Handler) postChat(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.PostMessage(r.Context(), caller(r), threadParam(r), b.Body)
	h.reply(w, http.StatusCreated, out, err)
}

func (h *Handler) inbox(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "closed" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "status is open or closed")
		return
	}
	out, err := h.svc.SupportInbox(r.Context(), status)
	h.reply(w, http.StatusOK, map[string]any{"threads": out}, err)
}

func (h *Handler) closeSupport(w http.ResponseWriter, r *http.Request) {
	thread := threadParam(r)
	err := h.svc.CloseSupport(r.Context(), thread)
	h.reply(w, http.StatusOK, map[string]string{"thread": thread, "status": "closed"}, err)
}

func (h *Handler) campaigns(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Campaigns(r.Context())
	h.reply(w, http.StatusOK, map[string]any{"campaigns": out}, err)
}

func (h *Handler) startCampaign(w http.ResponseWriter, r *http.Request) {
	var in CampaignInput
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.StartCampaign(r.Context(), in, caller(r).ID)
	h.reply(w, http.StatusAccepted, out, err)
}

func (h *Handler) audience(w http.ResponseWriter, r *http.Request) {
	ch := r.URL.Query().Get("channel")
	if ch != "push" && ch != "sms" && ch != "whatsapp" && ch != "email" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "channel is push, sms, whatsapp or email")
		return
	}
	n, err := h.svc.AudienceSize(r.Context(), ch)
	h.reply(w, http.StatusOK, map[string]any{"channel": ch, "people": n}, err)
}

func (h *Handler) messages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var user *uuid.UUID
	if v := q.Get("user_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "user_id must be a UUID")
			return
		}
		user = &id
	}
	var before *int64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "before is a message id")
			return
		}
		before = &n
	}
	out, err := h.svc.Log(r.Context(), user, before)
	h.reply(w, http.StatusOK, map[string]any{"messages": out}, err)
}

var unsubPage = template.Must(template.New("u").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Unsubscribed</title>
<style>body{font-family:system-ui,sans-serif;max-width:480px;margin:48px auto;padding:0 20px;line-height:1.5;color:#1d1b16}h1{font-size:22px}p{margin:8px 0}.muted{color:#6b665c}</style>
</head><body>
{{if .OK}}
<h1>You're unsubscribed</h1>
<p>We won't send you offers by {{.Channel}} any more. Order updates still arrive.</p>
<p lang="bn">আপনাকে আর {{.Channel}}-এ অফার পাঠানো হবে না। অর্ডারের খবর আগের মতোই পাবেন।</p>
<p lang="hi">अब आपको {{.Channel}} पर ऑफ़र नहीं भेजे जाएँगे। ऑर्डर की जानकारी पहले की तरह मिलती रहेगी।</p>
<p class="muted">Changed your mind? Switch offers back on in the app under Profile → Notifications.</p>
{{else}}
<h1>This link doesn't work</h1>
<p>It may be incomplete. You can switch offers off in the app under Profile → Notifications.</p>
{{end}}
</body></html>`))

func (h *Handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ok := false
	if u, err := uuid.Parse(q.Get("u")); err == nil {
		err := h.svc.Unsubscribe(r.Context(), u, q.Get("c"), q.Get("s"))
		ok = err == nil
		if err != nil && !errors.Is(err, error(errNotFound)) {
			h.log.Error("notify: unsubscribe", "err", err)
		}
	}
	names := map[string]string{"push": "app notifications", "sms": "SMS", "whatsapp": "WhatsApp", "email": "email", "all": "any channel"}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = unsubPage.Execute(w, map[string]any{"OK": ok, "Channel": names[q.Get("c")]})
}

// threadParam reads {thread}. Clients may send the colon encoded
// ("order%3A…"), which chi leaves as it is.
func threadParam(r *http.Request) string {
	raw := chi.URLParam(r, "thread")
	if s, err := url.PathUnescape(raw); err == nil {
		return s
	}
	return raw
}
