package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Fraud checks (#53).
//
// Two things happen by themselves, because they only take away a perk:
// a coupon for new customers counts everyone who ordered from the same phone,
// and an invite pays nothing when both sides used one phone. Everything else
// is a case in the admin queue. A person looks at it and limits the account
// (no coupons, invite rewards or automatic refunds), blocks it, or closes the
// case. Nobody is limited or blocked by a rule alone.

// Account states set by staff.
const (
	RiskLimited = "limited"
	RiskBlocked = "blocked"
)

var (
	errBlocked    = newErr(http.StatusForbidden, "account_disabled", "this account is blocked; contact support")
	errNotInQueue = newErr(http.StatusNotFound, "not_found", "this account isn't in the fraud queue")
)

// RiskRules are the admin's thresholds (settings key "risk").
type RiskRules struct {
	// PhoneCheck makes new-customer coupons and per-customer limits count
	// everyone who ordered from the same phone.
	PhoneCheck bool `json:"phone_check"`
	// A case opens when this many accounts ordered from one phone, ...
	PhoneAccounts int `json:"phone_accounts"`
	// ... when this many accounts at one door used new-customer coupons in 30 days, ...
	DoorAccounts int `json:"door_accounts"`
	// ... or when a customer had this many refunded complaints in 30 days,
	// making up at least this share of their orders.
	Refunds        int `json:"refunds"`
	RefundSharePct int `json:"refund_share_pct"`
}

// DefaultRiskRules are the launch defaults.
func DefaultRiskRules() RiskRules {
	return RiskRules{PhoneCheck: true, PhoneAccounts: 3, DoorAccounts: 3, Refunds: 3, RefundSharePct: 40}
}

// Validate keeps admin edits sane.
func (r RiskRules) Validate() error {
	switch {
	case r.PhoneAccounts < 2 || r.PhoneAccounts > 50 || r.DoorAccounts < 2 || r.DoorAccounts > 50:
		return errors.New("accounts must be 2 to 50")
	case r.Refunds < 2 || r.Refunds > 50:
		return errors.New("refunded complaints must be 2 to 50")
	case r.RefundSharePct < 1 || r.RefundSharePct > 100:
		return errors.New("the share of orders must be 1 to 100%")
	}
	return nil
}

// RiskRules in force now.
func (s *Service) RiskRules(ctx context.Context) RiskRules { return s.risk.Get(ctx) }

// SetPeople connects identity, for names in the queue and for blocking.
func (s *Service) SetPeople(p people.Directory) { s.people = p }

// ---------- the phone behind a request ----------

// DeviceHeader carries the app's own id for the phone or browser: random, or
// a hash, never a hardware number.
const DeviceHeader = "X-Device-ID"

var deviceID = regexp.MustCompile(`^[A-Za-z0-9-]{16,64}$`)

type deviceKey struct{}

// WithDevice puts the phone's id in the context. A missing or odd id is left out.
func WithDevice(ctx context.Context, id string) context.Context {
	if !deviceID.MatchString(id) {
		return ctx
	}
	return context.WithValue(ctx, deviceKey{}, id)
}

func deviceOf(ctx context.Context) string {
	id, _ := ctx.Value(deviceKey{}).(string)
	return id
}

func readDevice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithDevice(r.Context(), r.Header.Get(DeviceHeader))))
	})
}

// phoneToCheck is the phone whose other accounts count for coupons ("" = don't check).
func (s *Service) phoneToCheck(ctx context.Context) string {
	if !s.RiskRules(ctx).PhoneCheck {
		return ""
	}
	return deviceOf(ctx)
}

// needsPerson says why this customer's complaints can't be refunded
// automatically ("" = they can).
func (s *Service) needsPerson(ctx context.Context, customerID uuid.UUID) (string, error) {
	state, err := s.q.RiskState(ctx, customerID)
	if err != nil {
		return "", err
	}
	if state != "" {
		return "account is " + state + " after a fraud check", nil
	}
	open, err := s.q.OpenRefundCase(ctx, refundsKey(customerID))
	if err != nil || !open {
		return "", err
	}
	return "many refunds: see the fraud queue", nil
}

// ---------- finding cases ----------

func refundsKey(id uuid.UUID) string { return "refunds:" + id.String() }

// FindRisk looks at the last 30 days and opens a case for each finding. Running it
// again changes nothing unless a finding has grown.
func (s *Service) FindRisk(ctx context.Context, now time.Time) (int, error) {
	r := s.RiskRules(ctx)
	since := now.AddDate(0, 0, -30)
	var found []ordersdb.UpsertRiskCaseParams
	add := func(key, kind string, accounts []uuid.UUID, strength int32, detail map[string]any) {
		b, _ := json.Marshal(detail)
		found = append(found, ordersdb.UpsertRiskCaseParams{Key: key, Kind: kind, Accounts: accounts, Strength: strength, Detail: b})
	}
	phones, err := s.q.FindSharedPhones(ctx, ordersdb.FindSharedPhonesParams{Since: since, Accounts: int32(r.PhoneAccounts)})
	if err != nil {
		return 0, err
	}
	for _, p := range phones {
		add("phone:"+p.DeviceID, "shared_phone", p.Accounts, int32(len(p.Accounts)), map[string]any{})
	}
	doors, err := s.q.FindCouponDoors(ctx, ordersdb.FindCouponDoorsParams{Since: since, Accounts: int32(r.DoorAccounts)})
	if err != nil {
		return 0, err
	}
	for _, d := range doors {
		add("door:"+d.Door, "coupon_door", d.Accounts, int32(len(d.Accounts)), map[string]any{"address": d.Address, "codes": d.Codes, "discount_paise": d.DiscountPaise})
	}
	habits, err := s.q.FindRefundHabits(ctx, ordersdb.FindRefundHabitsParams{Since: since, Refunds: int32(r.Refunds), SharePct: int32(r.RefundSharePct)})
	if err != nil {
		return 0, err
	}
	for _, h := range habits {
		add(refundsKey(h.CustomerID), "refunds", []uuid.UUID{h.CustomerID}, h.Refunds,
			map[string]any{"refunds": h.Refunds, "refund_paise": h.RefundPaise, "orders": h.Orders})
	}
	opened := 0
	for _, f := range found { // at most 600 a run, nearly all unchanged
		n, err := s.q.UpsertRiskCase(ctx, f)
		if err != nil {
			return opened, err
		}
		opened += int(n)
	}
	return opened, nil
}

// RunRisk looks for new cases every 10 minutes.
func (s *Service) RunRisk(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if n, err := s.FindRisk(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.log.Error("orders: fraud checks", "err", err)
		} else if n > 0 {
			s.log.Info("orders: fraud cases opened or grown", "cases", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ---------- the queue ----------

// RiskAccount is one customer in a case, with what helps to decide.
type RiskAccount struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Phone  string    `json:"phone"`
	State  string    `json:"state"` // ok, limited, blocked
	Note   string    `json:"note,omitempty"`
	Orders int32     `json:"orders"` // delivered, ever
	// SpentPaise is before refunds.
	SpentPaise  int64 `json:"spent_paise"`
	Refunds     int32 `json:"refunds"`
	RefundPaise int64 `json:"refund_paise"`
}

// RiskCase is one finding.
type RiskCase struct {
	ID        uuid.UUID       `json:"id"`
	Kind      string          `json:"kind"` // shared_phone, coupon_door, refunds
	Status    string          `json:"status"`
	Detail    json.RawMessage `json:"detail"`
	Accounts  []RiskAccount   `json:"accounts"`
	Note      string          `json:"note,omitempty"`
	OpenedAt  time.Time       `json:"opened_at"`
	DecidedAt *time.Time      `json:"decided_at,omitempty"`
}

// maxCaseAccounts keeps a case readable; the newest accounts come first.
const maxCaseAccounts = 30

func (s *Service) riskPeople(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]RiskAccount, error) {
	out := make(map[uuid.UUID]RiskAccount, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.RiskPeople(ctx, ids)
	if err != nil {
		return nil, err
	}
	var who map[uuid.UUID]people.Person
	if s.people != nil {
		if who, err = s.people.Look(ctx, ids); err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		a := RiskAccount{ID: r.CustomerID, Name: who[r.CustomerID].Name, Phone: who[r.CustomerID].Phone, State: r.State, Note: r.Note,
			Orders: r.Orders, SpentPaise: r.SpentPaise, Refunds: r.Refunds, RefundPaise: r.RefundPaise}
		if who[r.CustomerID].Status == "disabled" { // also when blocked on the Customers page
			a.State = RiskBlocked
		}
		if a.State == "" {
			a.State = "ok"
		}
		out[r.CustomerID] = a
	}
	return out, nil
}

// RiskCases is a page of the queue, newest first.
func (s *Service) RiskCases(ctx context.Context, status, kind string, p httpx.Page) ([]RiskCase, bool, error) {
	rows, err := s.q.ListRiskCases(ctx, ordersdb.ListRiskCasesParams{Status: status, Kind: pgtype.Text{String: kind, Valid: kind != ""}, Lim: int32(p.Limit + 1), Off: int32(p.Offset)})
	if err != nil {
		return nil, false, err
	}
	rows, more := httpx.Trim(rows, p)
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for i := range rows {
		if len(rows[i].Accounts) > maxCaseAccounts {
			rows[i].Accounts = rows[i].Accounts[:maxCaseAccounts]
		}
		for _, a := range rows[i].Accounts {
			if !seen[a] {
				seen[a] = true
				ids = append(ids, a)
			}
		}
	}
	who, err := s.riskPeople(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	out := make([]RiskCase, len(rows))
	for i, r := range rows {
		c := RiskCase{ID: r.ID, Kind: r.Kind, Status: r.Status, Detail: r.Detail, Note: r.Note, OpenedAt: r.OpenedAt, DecidedAt: r.DecidedAt, Accounts: []RiskAccount{}}
		for _, a := range r.Accounts {
			c.Accounts = append(c.Accounts, who[a])
		}
		out[i] = c
	}
	return out, more, nil
}

// RiskAccounts lists limited and blocked customers, newest decision first.
func (s *Service) RiskAccounts(ctx context.Context, p httpx.Page) ([]RiskAccount, bool, error) {
	ids, err := s.q.ListRiskAccounts(ctx, ordersdb.ListRiskAccountsParams{Lim: int32(p.Limit + 1), Off: int32(p.Offset)})
	if err != nil {
		return nil, false, err
	}
	ids, more := httpx.Trim(ids, p)
	who, err := s.riskPeople(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	out := make([]RiskAccount, len(ids))
	for i, id := range ids {
		out[i] = who[id]
	}
	return out, more, nil
}

// CloseRiskCase says a person has dealt with a case.
func (s *Service) CloseRiskCase(ctx context.Context, id uuid.UUID, note string, by uuid.UUID) error {
	if len(note) > 300 {
		return invalid("the note is too long")
	}
	n, err := s.q.CloseRiskCase(ctx, ordersdb.CloseRiskCaseParams{ID: id, Note: strings.TrimSpace(note), DecidedBy: uuid.NullUUID{UUID: by, Valid: true}})
	if err == nil && n == 0 {
		return newErr(http.StatusConflict, "already_closed", "this case is already closed")
	}
	return err
}

// SetRiskState limits, blocks or clears a customer the rules pointed at.
func (s *Service) SetRiskState(ctx context.Context, id uuid.UUID, state, note string, by uuid.UUID) error {
	note = strings.TrimSpace(note)
	switch {
	case state != "ok" && state != RiskLimited && state != RiskBlocked:
		return invalid("state must be ok, limited or blocked")
	case state != "ok" && note == "":
		return invalid("say why, so a colleague can answer the customer")
	case len(note) > 300:
		return invalid("the note is too long")
	}
	if ok, err := s.q.InRiskCase(ctx, id); err != nil {
		return err
	} else if !ok {
		return errNotInQueue
	}
	// Identity first: if it fails nothing has changed, and trying again is safe.
	if s.people == nil {
		return errors.New("orders: identity isn't connected")
	}
	err := s.people.SetBlocked(ctx, id, state == RiskBlocked)
	switch {
	case errors.Is(err, people.ErrNotFound) && state == RiskBlocked:
		return newErr(http.StatusConflict, "account_deleted", "this account was deleted, so there is nothing to block")
	case errors.Is(err, people.ErrNotFound): // a deleted account can't sign in anyway
	case err != nil:
		return fmt.Errorf("orders: block: %w", err)
	}
	if state == "ok" {
		return s.q.ClearRiskState(ctx, id)
	}
	return s.q.SetRiskState(ctx, ordersdb.SetRiskStateParams{CustomerID: id, State: state, Note: note, DecidedBy: uuid.NullUUID{UUID: by, Valid: true}})
}

// ---------- HTTP ----------

func (h *Handler) riskRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Staff())
		r.Get("/v1/admin/risk", h.riskCases)
		r.Post("/v1/admin/risk/{id}/close", h.closeRiskCase)
		r.Get("/v1/admin/risk/accounts", h.riskAccounts)
		r.Put("/v1/admin/risk/accounts/{id}", h.setRiskState)
		r.Get("/v1/admin/settings/risk", h.getRiskRules)
		r.Put("/v1/admin/settings/risk", h.putRiskRules)
	})
}

func (h *Handler) riskCases(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	out, more, err := h.svc.RiskCases(r.Context(), status, r.URL.Query().Get("kind"), p)
	h.reply(w, http.StatusOK, map[string]any{"cases": out, "has_more": more}, err)
}

func (h *Handler) riskAccounts(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.ReadPage(w, r)
	if !ok {
		return
	}
	out, more, err := h.svc.RiskAccounts(r.Context(), p)
	h.reply(w, http.StatusOK, map[string]any{"accounts": out, "has_more": more}, err)
}

func (h *Handler) closeRiskCase(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	h.reply(w, http.StatusOK, map[string]string{"status": "closed"}, h.svc.CloseRiskCase(r.Context(), id, in.Note, customerID(r)))
}

func (h *Handler) setRiskState(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		State string `json:"state"`
		Note  string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	h.reply(w, http.StatusOK, map[string]string{"state": in.State}, h.svc.SetRiskState(r.Context(), id, in.State, in.Note, customerID(r)))
}

func (h *Handler) getRiskRules(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.RiskRules(r.Context()))
}

func (h *Handler) putRiskRules(w http.ResponseWriter, r *http.Request) {
	in := h.svc.RiskRules(r.Context()) // fields left out keep their value
	if !decode(w, r, &in) {
		return
	}
	err := h.svc.risk.Put(r.Context(), in, customerID(r))
	if errors.Is(err, settings.ErrInvalid) {
		err = invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	h.reply(w, http.StatusOK, in, err)
}
