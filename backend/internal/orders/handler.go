package orders

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Handler exposes orders over HTTP.
type Handler struct {
	svc      *Service
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewHandler returns the orders HTTP handler.
func NewHandler(svc *Service, v *auth.Verifier, log *slog.Logger) *Handler {
	return &Handler{svc: svc, verifier: v, log: log}
}

// Routes mounts the public endpoints. All but the offer list need a valid access token.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/v1/offers", h.badges)       // public offers only: the website shows them before login
	r.Get("/v1/track/{token}", h.track) // the receiver of a gift order has no account
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Use(readDevice) // which phone, for coupons (#53)
		r.Post("/v1/orders/quote", h.quote)
		r.Post("/v1/orders", h.place)
		r.Get("/v1/orders", h.listMine)
		r.Get("/v1/orders/my-data", h.myData)
		r.Post("/v1/orders/{id}/cancel", h.change(StatusCancelled))
		r.Post("/v1/orders/{id}/schedule", h.reschedule)
		h.groupRoutes(r)
		r.Post("/v1/orders/{id}/pay", h.payOrder)
		r.Post("/v1/orders/{id}/pay-cash", h.payCash)
		r.Post("/v1/orders/{id}/payment-check", h.paymentCheck)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware())
		r.Get("/v1/orders/{id}", h.get)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleRestaurantManager, auth.RoleRestaurantStaff))
		r.Get("/v1/restaurants/{restaurantID}/orders/open", h.board)
		r.Post("/v1/orders/{id}/accept", h.change(StatusAccepted))
		r.Post("/v1/orders/{id}/reject", h.change(StatusRejected))
		r.Post("/v1/orders/{id}/ready", h.change(StatusReady))
		r.Post("/v1/orders/{id}/handover", h.change(StatusPickedUp))
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/orders", h.adminList)
		r.Get("/v1/admin/settings/pricing", h.getPricing)
		r.Put("/v1/admin/settings/pricing", h.putPricing)
		r.Post("/v1/admin/orders/{id}/cancel", h.change(StatusCancelled))
		r.Post("/v1/admin/orders/{id}/refund", h.adminRefund)
		r.Get("/v1/admin/settings/safeguards", h.getSafeguards)
		r.Put("/v1/admin/settings/safeguards", h.putSafeguards)
		r.Get("/v1/admin/customers/{customerID}/refunds", h.refundUse)
		r.Get("/v1/admin/coupons", h.listCoupons)
		r.Post("/v1/admin/coupons", h.createCoupon)
		r.Put("/v1/admin/coupons/{couponID}", h.updateCoupon)
	})
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRider))
		r.Get("/v1/rider/orders", h.riderTrips)
		r.Post("/v1/orders/{id}/deliver", h.change(StatusDelivered))
	})
	h.supportRoutes(r)
	h.ratingRoutes(r)
	h.opsRoutes(r)
	h.ownOfferRoutes(r)
	h.membershipRoutes(r)
	h.referralRoutes(r)
	h.giftRoutes(r)
	h.partyRoutes(r)
	h.posRoutes(r)
	h.riskRoutes(r)
	h.analyticsRoutes(r)
}

// InternalRoutes mounts service-to-service endpoints (guarded by the caller).
func (h *Handler) InternalRoutes(r chi.Router) {
	r.Post("/internal/v1/orders/{id}/assign", h.assign)
	r.Post("/internal/v1/orders/{id}/undeliverable", h.undeliverable)
	r.Post("/internal/v1/orders/{id}/unassign", h.unassign)
	r.Get("/internal/v1/customers/{id}/standing", h.standing)
}

func (h *Handler) quote(w http.ResponseWriter, r *http.Request) {
	var c Cart
	if !decode(w, r, &c) {
		return
	}
	cl, _ := auth.FromContext(r.Context())
	uid, _ := cl.UserID()
	q, err := h.svc.Quote(r.Context(), uid, c)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, q)
}

func (h *Handler) place(w http.ResponseWriter, r *http.Request) {
	var p PlaceRequest
	if !decode(w, r, &p) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	o, err := h.svc.Place(r.Context(), uid, p)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, o)
}

func (h *Handler) listMine(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	var before *time.Time
	if v := r.URL.Query().Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "before must be an RFC 3339 time")
			return
		}
		before = &t
	}
	os, err := h.svc.ListMine(r.Context(), uid, before)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

func (h *Handler) adminList(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := AdminFilter{Status: q.Get("status"), Code: q.Get("code")}
	if f.Status != "" && !validStatus(f.Status) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "unknown status")
		return
	}
	if v := q.Get("restaurant_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "restaurant_id must be a UUID")
			return
		}
		f.RestaurantID = id
	}
	os, more, err := h.svc.AdminList(r.Context(), f, p)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os, "has_more": more})
}

func (h *Handler) getPricing(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Pricing(r.Context()))
}

func (h *Handler) putPricing(w http.ResponseWriter, r *http.Request) {
	// Start from what is saved, so a form that sends only some fields
	// (e.g. just the surge switch) leaves the others as they are.
	p := h.svc.Pricing(r.Context())
	if !decode(w, r, &p) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	out, err := h.svc.SetPricing(r.Context(), p, uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) getSafeguards(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Safeguards(r.Context()))
}

func (h *Handler) putSafeguards(w http.ResponseWriter, r *http.Request) {
	g := h.svc.Safeguards(r.Context()) // a form may send only some fields
	if !decode(w, r, &g) {
		return
	}
	out, err := h.svc.SetSafeguards(r.Context(), g, customerID(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// refundUse: a customer's refunds this month against the limits (admin).
func (h *Handler) refundUse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "customerID")
	if !ok {
		return
	}
	u, err := h.svc.RefundUse(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, u)
}

func customerID(r *http.Request) uuid.UUID {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	return uid
}

func (h *Handler) payOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		ReturnURL string `json:"return_url"`
	}
	if r.ContentLength != 0 && !decode(w, r, &b) {
		return
	}
	link, err := h.svc.Pay(r.Context(), customerID(r), id, b.ReturnURL)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, link)
}

func (h *Handler) payCash(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	o, err := h.svc.PayCash(r.Context(), customerID(r), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (h *Handler) paymentCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	o, err := h.svc.CheckPayment(r.Context(), customerID(r), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (h *Handler) badges(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.Badges(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.JSON(w, http.StatusOK, b)
}

func (h *Handler) listCoupons(w http.ResponseWriter, r *http.Request) {
	cs, err := h.svc.ListCoupons(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"coupons": cs})
}

func (h *Handler) createCoupon(w http.ResponseWriter, r *http.Request) {
	var in CouponInput
	if !decode(w, r, &in) {
		return
	}
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	out, err := h.svc.CreateCoupon(r.Context(), in, uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateCoupon(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "couponID")
	if !ok {
		return
	}
	var in CouponInput
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.UpdateCoupon(r.Context(), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	o, err := h.svc.Get(r.Context(), c, id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

func (h *Handler) board(w http.ResponseWriter, r *http.Request) {
	rid, ok := pathID(w, r, "restaurantID")
	if !ok {
		return
	}
	c, _ := auth.FromContext(r.Context())
	os, err := h.svc.RestaurantBoard(r.Context(), c, rid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

func (h *Handler) riderTrips(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.FromContext(r.Context())
	uid, _ := c.UserID()
	os, err := h.svc.RiderTrips(r.Context(), uid)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"orders": os})
}

type changeBody struct {
	RefundTo    string `json:"refund_to"`
	Fault       string `json:"fault"`
	PrepMinutes int    `json:"prep_minutes"`
	Reason      string `json:"reason"`
	OTP         string `json:"otp"`
}

func (h *Handler) change(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var b changeBody
		if r.ContentLength != 0 && !decode(w, r, &b) {
			return
		}
		c, _ := auth.FromContext(r.Context())
		o, err := h.svc.Transition(r.Context(), c, id, Change{To: to, PrepMinutes: b.PrepMinutes, Reason: b.Reason, OTP: b.OTP, RefundTo: b.RefundTo, Fault: b.Fault})
		if err != nil {
			h.fail(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, o)
	}
}

func (h *Handler) assign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		RiderID uuid.UUID `json:"rider_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.AssignRider(r.Context(), id, b.RiderID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unassign takes the order back from its rider (dispatch reassigns it, #30).
func (h *Handler) unassign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		RiderID uuid.UUID `json:"rider_id"`
		Note    string    `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.UnassignRider(r.Context(), id, b.RiderID, b.Note); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// undeliverable closes an order the rider couldn't hand over (dispatch checked the wait, calls and photo).
func (h *Handler) undeliverable(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		RiderID uuid.UUID `json:"rider_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	if _, err := h.svc.Undeliverable(r.Context(), id, b.RiderID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		if e.Fields != nil {
			httpx.FailFields(w, e.Status, e.Code, e.Message, e.Fields)
			return
		}
		httpx.Fail(w, e.Status, e.Code, e.Message)
		return
	}
	h.log.Error("orders: request failed", "err", err)
	httpx.Fail(w, http.StatusInternalServerError, "internal", "something went wrong")
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", name+" must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return false
	}
	return true
}

// adminRefund refunds a delivered order from the admin order page (#30).
func (h *Handler) adminRefund(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var d Decision
	if !decode(w, r, &d) {
		return
	}
	if d.RefundPaise <= 0 {
		h.fail(w, invalid("enter an amount to refund"))
		return
	}
	out, err := h.svc.AdminRefund(r.Context(), customerID(r), id, d)
	h.reply(w, http.StatusOK, out, err)
}
