package dispatch

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

func staff(r *http.Request) uuid.UUID {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	return id
}

func (h *Handler) profile(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Profile(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) submitKYC(w http.ResponseWriter, r *http.Request) {
	var b KYCInput
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.SubmitKYC(r.Context(), rider(r), b)
	h.reply(w, out, err)
}

func (h *Handler) setZone(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ZoneID *uuid.UUID `json:"zone_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.SetZone(r.Context(), rider(r), b.ZoneID)
	h.reply(w, out, err)
}

func (h *Handler) cash(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.RiderCash(r.Context(), rider(r))
	h.reply(w, out, err)
}

func (h *Handler) riderIncentives(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.TodayIncentives(r.Context(), rider(r))
	h.reply(w, map[string]any{"incentives": out}, err)
}

func (h *Handler) weeks(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Weeks(r.Context(), rider(r), 8)
	h.reply(w, map[string]any{"weeks": out}, err)
}

// Help is what the rider's insurance and safety pages show.
type Help struct {
	InsurerName        string `json:"insurer_name"`
	InsuranceHelpline  string `json:"insurance_helpline"`
	AccidentCoverPaise int64  `json:"accident_cover_paise"`
	HospitalCoverPaise int64  `json:"hospital_cover_paise"`
	CashLimitPaise     int64  `json:"cash_limit_paise"`
}

func (h *Handler) help(w http.ResponseWriter, r *http.Request) {
	rr := h.svc.RiderRules(r.Context())
	httpx.JSON(w, http.StatusOK, Help{InsurerName: rr.InsurerName, InsuranceHelpline: rr.InsuranceHelpline,
		AccidentCoverPaise: rr.AccidentCoverPaise, HospitalCoverPaise: rr.HospitalCoverPaise, CashLimitPaise: rr.CashLimitPaise})
}

func (h *Handler) sos(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	}
	if r.ContentLength != 0 && !decode(w, r, &b) {
		return
	}
	out, err := h.svc.RaiseSOS(r.Context(), rider(r), b.Lat, b.Lng)
	h.reply(w, out, err)
}

func (h *Handler) unreachableState(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "orderID"); ok {
		out, err := h.svc.UnreachableState(r.Context(), rider(r), id)
		h.reply(w, out, err)
	}
}

func (h *Handler) startUnreachable(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "orderID"); ok {
		out, err := h.svc.StartUnreachable(r.Context(), rider(r), id)
		h.reply(w, out, err)
	}
}

func (h *Handler) unreachableCall(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "orderID"); ok {
		out, err := h.svc.CountCall(r.Context(), rider(r), id)
		h.reply(w, out, err)
	}
}

// closeUnreachable takes the door photo as multipart field "photo".
func (h *Handler) closeUnreachable(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	f, _, err := r.FormFile("photo")
	if err != nil {
		h.fail(w, errBadPhoto)
		return
	}
	defer f.Close()
	photo, err := io.ReadAll(f)
	if err != nil {
		h.fail(w, errBadPhoto)
		return
	}
	out, err := h.svc.CloseUnreachable(r.Context(), rider(r), id, photo)
	h.reply(w, out, err)
}

// riderBanks tells the ledger where to send rider pay: the account holder, the
// last four digits and the IFSC of verified riders only.
func (h *Handler) riderBanks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send ids")
		return
	}
	out, err := h.svc.RiderBanks(r.Context(), in.IDs)
	h.reply(w, map[string]any{"riders": out}, err)
}

func (h *Handler) getRiderRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.RiderRules(r.Context()))
}

// putRiderRules merges the change into the saved rules, so a form that sends
// only some fields leaves the rest alone.
func (h *Handler) putRiderRules(w http.ResponseWriter, r *http.Request) {
	v := h.svc.RiderRules(r.Context())
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "body must be valid JSON")
		return
	}
	if err := h.svc.SetRiderRules(r.Context(), v, staff(r)); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, h.svc.RiderRules(r.Context()))
}

func (h *Handler) adminRiders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("kyc_status")
	if status != "" && status != "none" && status != "verified" && status != "failed" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "kyc_status must be none, verified or failed")
		return
	}
	out, err := h.svc.AdminRiders(r.Context(), status, q.Get("q"))
	h.reply(w, map[string]any{"riders": out}, err)
}

func (h *Handler) recordDeposit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "riderID")
	if !ok {
		return
	}
	var b struct {
		AmountPaise int64  `json:"amount_paise"`
		Method      string `json:"method"`
		Reference   string `json:"reference"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.RecordDeposit(r.Context(), id, b.AmountPaise, b.Method, b.Reference, staff(r))
	h.reply(w, out, err)
}

func (h *Handler) adminRiderCash(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "riderID"); ok {
		out, err := h.svc.RiderCash(r.Context(), id)
		h.reply(w, out, err)
	}
}

func (h *Handler) listIncentives(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Incentives(r.Context())
	h.reply(w, map[string]any{"incentives": out}, err)
}

func (h *Handler) createIncentive(w http.ResponseWriter, r *http.Request) {
	var b IncentiveInput
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.SaveIncentive(r.Context(), nil, b, staff(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateIncentive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b IncentiveInput
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.SaveIncentive(r.Context(), &id, b, staff(r))
	h.reply(w, out, err)
}

func (h *Handler) listSOS(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListSOS(r.Context(), r.URL.Query().Get("open") == "true")
	h.reply(w, map[string]any{"alerts": out}, err)
}

func (h *Handler) resolveSOS(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	out, err := h.svc.ResolveSOS(r.Context(), id, b.Note, staff(r))
	h.reply(w, out, err)
}

func (h *Handler) doorstepPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	b, err := h.svc.DoorstepPhoto(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(b)
}

// live is the admin map: online riders and open trips (#30).
func (h *Handler) live(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.LiveMap(r.Context())
	h.reply(w, out, err)
}

// reassign moves a trip to another rider before pickup (#30).
func (h *Handler) reassign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "orderID")
	if !ok {
		return
	}
	var b struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.Reassign(r.Context(), id, b.Reason); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
