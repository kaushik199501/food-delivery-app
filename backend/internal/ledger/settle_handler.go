package ledger

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

func (h *Handler) restaurantPayouts(w http.ResponseWriter, r *http.Request) {
	id, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ForRestaurant(r.Context(), id, time.Now())
	h.reply(w, out, err)
}

// payoutFor loads a payout the caller may see (its restaurant's owner or an admin).
func (h *Handler) payoutFor(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := pathID(w, r, "payoutID")
	if !ok {
		return uuid.Nil, false
	}
	p, err := h.svc.GetPayout(r.Context(), id)
	if err == nil && !canSeeMoney(r, p.RestaurantID) {
		err = errNoPayout // don't tell others it exists
	}
	if err != nil {
		h.reply(w, nil, err)
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) invoice(w http.ResponseWriter, r *http.Request) {
	id, ok := h.payoutFor(w, r)
	if !ok {
		return
	}
	p, err := h.svc.GetPayout(r.Context(), id)
	if err != nil {
		h.reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="invoice-`+strings.ReplaceAll(p.InvoiceNo, "/", "-")+`.pdf"`)
	w.Header().Set("Cache-Control", "private, no-store")
	if err := WriteInvoice(w, *p, h.svc.Finance(r.Context())); err != nil {
		h.log.Error("ledger: invoice", "payout", id, "err", err)
	}
}

func (h *Handler) payoutLines(w http.ResponseWriter, r *http.Request) {
	id, ok := h.payoutFor(w, r)
	if !ok {
		return
	}
	csvHeaders(w, "payout-"+id.String()[:8]+".csv")
	if err := h.svc.ExportPayoutLines(r.Context(), w, id); err != nil {
		h.log.Error("ledger: payout lines", "payout", id, "err", err)
	}
}

func csvHeaders(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
}

func (h *Handler) adminPayouts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f PayoutFilter
	if v := q.Get("week"); v != "" {
		t, err := time.ParseInLocation(time.DateOnly, v, kolkata)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "week is a date like 2026-12-21")
			return
		}
		f.Week = &t
	}
	switch v := q.Get("status"); v {
	case "", "ready", "sending", "paid", "failed":
		f.Status = v
	default:
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "status is ready, sending, paid or failed")
		return
	}
	if v := q.Get("restaurant_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "restaurant_id must be a UUID")
			return
		}
		f.RestaurantID = &id
	}
	out, err := h.svc.ListPayouts(r.Context(), f)
	h.reply(w, map[string]any{"payouts": out}, err)
}

func (h *Handler) runPayouts(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Week string `json:"week"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b)
	now := time.Now()
	week := WeekStart(now).AddDate(0, 0, -7) // last week by default
	if b.Week != "" {
		t, err := time.ParseInLocation(time.DateOnly, b.Week, kolkata)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "week is a date like 2026-12-21")
			return
		}
		week = t
	}
	c, _ := auth.FromContext(r.Context())
	by, _ := c.UserID()
	out, err := h.svc.RunPayouts(r.Context(), week, &by, now)
	h.reply(w, out, err)
}

func (h *Handler) sendPayouts(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.SendPayouts(r.Context(), nil, r.URL.Query().Get("retry") == "true")
	h.reply(w, out, err)
}

func (h *Handler) sendPayout(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "payoutID")
	if !ok {
		return
	}
	out, err := h.svc.SendPayouts(r.Context(), &id, true)
	h.reply(w, out, err)
}

func (h *Handler) markPaid(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "payoutID")
	if !ok {
		return
	}
	var b struct {
		Reference string `json:"reference"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b); err != nil || len(strings.TrimSpace(b.Reference)) < 6 || len(b.Reference) > 40 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "type the bank reference (UTR), 6 to 40 characters")
		return
	}
	err := h.svc.MarkPaid(r.Context(), id, strings.TrimSpace(b.Reference))
	h.reply(w, map[string]any{"id": id, "status": "paid"}, err)
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = time.Now().In(kolkata).Format("2006-01")
	}
	out, err := h.svc.MonthSummary(r.Context(), month)
	h.reply(w, out, err)
}

func (h *Handler) exportSales(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, _, err := dateRange(q.Get("from"), q.Get("to")); err != nil {
		h.reply(w, nil, err)
		return
	}
	csvHeaders(w, "sales-"+q.Get("from")+"-to-"+q.Get("to")+".csv")
	if err := h.svc.ExportSales(r.Context(), w, q.Get("from"), q.Get("to")); err != nil {
		h.log.Error("ledger: sales export", "err", err)
	}
}

func (h *Handler) exportPayouts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, _, err := dateRange(q.Get("from"), q.Get("to")); err != nil {
		h.reply(w, nil, err)
		return
	}
	csvHeaders(w, "payouts-"+q.Get("from")+"-to-"+q.Get("to")+".csv")
	if err := h.svc.ExportPayouts(r.Context(), w, q.Get("from"), q.Get("to")); err != nil {
		h.log.Error("ledger: payouts export", "err", err)
	}
}

func (h *Handler) getFinance(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Finance(r.Context()))
}

// putFinance merges the fields sent into the saved settings.
func (h *Handler) putFinance(w http.ResponseWriter, r *http.Request) {
	f := h.svc.Finance(r.Context())
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&f); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send the finance settings as JSON")
		return
	}
	f.GSTIN, f.PAN, f.InvoicePrefix = strings.ToUpper(strings.TrimSpace(f.GSTIN)), strings.ToUpper(strings.TrimSpace(f.PAN)), strings.ToUpper(strings.TrimSpace(f.InvoicePrefix))
	c, _ := auth.FromContext(r.Context())
	by, _ := c.UserID()
	err := h.svc.SaveFinance(r.Context(), f, by)
	if errors.Is(err, settings.ErrInvalid) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		return
	}
	h.reply(w, f, err)
}
