package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Rider pay (#52).
//
// Every Monday each rider gets what we owe them, free: pay, tips and bonuses,
// less the cash they still hold and any advance. A rider who needs money
// sooner withdraws it for a small fee, or takes a small advance that the next
// earnings pay back. An advance costs nothing.
//
//	rider_paid             Dr rider payable, Cr bank (what reaches them), Cr withdrawal fees and GST
//	rider_advance          Dr rider advance, Cr bank
//	rider_advance_repaid   Dr rider payable, Cr rider advance
//	rider_payout_returned  the first or second one undone: the bank refused it
//
// The entry is booked before the bank is called, under a lock per rider, so two
// requests can't spend the same money. A bank that doesn't answer is asked again
// with the same payout id.

// Entry kinds.
const (
	KindRiderPaid          = "rider_paid"
	KindRiderAdvance       = "rider_advance"
	KindRiderAdvanceRepaid = "rider_advance_repaid"
	KindRiderReturned      = "rider_payout_returned"
)

var accWithdrawFees = platform("rider_withdraw_fees", "revenue", "Rider withdrawal fees")

func accRiderAdvance(r uuid.UUID) Account {
	return owned("rider", r, "advance", "asset", "Advance to rider") // the name is used in queries
}

var (
	errTooLittle  = &Error{http.StatusBadRequest, "too_little", "that's less than the smallest amount"}
	errTooMuch    = &Error{http.StatusConflict, "too_much", "that's more than you can take now"}
	errDayLimit   = &Error{http.StatusConflict, "day_limit", "you've reached today's limit; try again tomorrow"}
	errNoBank     = &Error{http.StatusConflict, "no_bank", "your bank details aren't verified yet"}
	errBankNo     = &Error{http.StatusBadGateway, "bank_refused", "the bank refused the transfer; your balance is unchanged"}
	errAdvanceOff = &Error{http.StatusConflict, "advance_unavailable", "you can't take an advance now"}
)

// RiderPay are the admin's rules (settings key "rider_pay").
type RiderPay struct {
	WeeklyOn             bool  `json:"weekly_on"`        // pay every Monday by itself
	WeeklyMinPaise       int64 `json:"weekly_min_paise"` // less than this waits a week
	InstantFeePaise      int64 `json:"instant_fee_paise"`
	InstantMinPaise      int64 `json:"instant_min_paise"`
	InstantDayPaise      int64 `json:"instant_day_paise"` // most in a day
	InstantDayTimes      int   `json:"instant_day_times"`
	AdvanceOn            bool  `json:"advance_on"`
	AdvanceMaxPaise      int64 `json:"advance_max_paise"`
	AdvancePct           int64 `json:"advance_pct"`        // of an average week's earnings
	AdvanceAfterDays     int   `json:"advance_after_days"` // since the first earnings
	AdvanceMinTakenPaise int64 `json:"advance_min_paise"`
}

// DefaultRiderPay are the launch defaults.
func DefaultRiderPay() RiderPay {
	return RiderPay{
		WeeklyOn: true, WeeklyMinPaise: 5000,
		InstantFeePaise: 500, InstantMinPaise: 10000, InstantDayPaise: 500000, InstantDayTimes: 3,
		AdvanceOn: true, AdvanceMaxPaise: 100000, AdvancePct: 30, AdvanceAfterDays: 28, AdvanceMinTakenPaise: 10000,
	}
}

// Validate keeps admin edits sane.
func (r RiderPay) Validate() error {
	switch {
	case r.WeeklyMinPaise < 100 || r.WeeklyMinPaise > 100000:
		return errors.New("the smallest weekly payout must be ₹1 to ₹1,000")
	case r.InstantFeePaise < 0 || r.InstantFeePaise > 5000:
		return errors.New("the withdrawal fee must be ₹0 to ₹50")
	case r.InstantMinPaise < 1000 || r.InstantMinPaise > 100000 || r.InstantMinPaise <= r.InstantFeePaise:
		return errors.New("the smallest withdrawal must be ₹10 to ₹1,000 and more than the fee")
	case r.InstantDayPaise < r.InstantMinPaise || r.InstantDayPaise > 5000000:
		return errors.New("the most in a day must be between the smallest withdrawal and ₹50,000")
	case r.InstantDayTimes < 1 || r.InstantDayTimes > 20:
		return errors.New("withdrawals a day must be 1 to 20")
	case r.AdvanceMaxPaise < r.AdvanceMinTakenPaise || r.AdvanceMaxPaise > 1000000:
		return errors.New("the largest advance must be between the smallest one and ₹10,000")
	case r.AdvanceMinTakenPaise < 1000:
		return errors.New("the smallest advance must be ₹10 or more")
	case r.AdvancePct < 1 || r.AdvancePct > 100:
		return errors.New("the share of a week's earnings must be 1 to 100%")
	case r.AdvanceAfterDays < 0 || r.AdvanceAfterDays > 365:
		return errors.New("days before a first advance must be 0 to 365")
	}
	return nil
}

// Riders tells the ledger where a rider's pay goes. Riders whose documents
// aren't verified are left out.
type Riders interface {
	Banks(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error)
}

// HTTPRiders reads bank details from dispatch's internal API.
type HTTPRiders struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

// Banks implements Riders.
func (c *HTTPRiders) Banks(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error) {
	body, _ := json.Marshal(map[string]any{"ids": ids})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/riders/banks", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dispatch rider banks: status %d", res.StatusCode)
	}
	var got struct {
		Riders []struct {
			RiderID uuid.UUID `json:"rider_id"`
			Billing
		} `json:"riders"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Billing, len(got.Riders))
	for _, r := range got.Riders {
		out[r.RiderID] = r.Billing
	}
	return out, nil
}

// SetRiders connects rider bank details (dispatch).
func (s *Service) SetRiders(r Riders) { s.riders = r }

func (s *Service) bankOf(ctx context.Context, rider uuid.UUID) (Billing, error) {
	if s.riders == nil {
		return Billing{}, errNoBank
	}
	m, err := s.riders.Banks(ctx, []uuid.UUID{rider})
	if err != nil {
		return Billing{}, err
	}
	b, ok := m[rider]
	if !ok || b.BankLast4 == "" {
		return Billing{}, errNoBank
	}
	return b, nil
}

// RiderPayRules in force now.
func (s *Service) RiderPayRules(ctx context.Context) RiderPay { return s.riderPay.Get(ctx) }

// RiderPayout is money sent to a rider.
type RiderPayout struct {
	ID          uuid.UUID  `json:"id"`
	RiderID     uuid.UUID  `json:"rider_id"`
	RiderName   string     `json:"rider_name,omitempty"` // finance's list only
	Kind        string     `json:"kind"`                 // weekly, instant, advance
	AmountPaise int64      `json:"amount_paise"`
	FeePaise    int64      `json:"fee_paise"`
	PayPaise    int64      `json:"pay_paise"`
	Status      string     `json:"status"` // sending, paid, failed
	Reference   string     `json:"reference,omitempty"`
	Failure     string     `json:"failure,omitempty"`
	BankLast4   string     `json:"bank_last4"`
	CreatedAt   time.Time  `json:"created_at"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
}

func riderPayoutOf(r ledgerdb.LedgerRiderPayout) RiderPayout {
	return RiderPayout{ID: r.ID, RiderID: r.RiderID, Kind: r.Kind, AmountPaise: r.AmountPaise, FeePaise: r.FeePaise, PayPaise: r.PayPaise,
		Status: r.Status, Reference: r.Reference, Failure: r.Failure, BankLast4: r.BankLast4, CreatedAt: r.CreatedAt, PaidAt: r.PaidAt}
}

func riderPayoutsOf(rows []ledgerdb.LedgerRiderPayout) []RiderPayout {
	out := make([]RiderPayout, len(rows))
	for i, r := range rows {
		out[i] = riderPayoutOf(r)
	}
	return out
}

// RiderMoney is the withdraw screen.
type RiderMoney struct {
	RiderSummary
	FeePaise     int64  `json:"fee_paise"`
	MinPaise     int64  `json:"min_paise"`
	MaxPaise     int64  `json:"max_paise"`         // most that can be withdrawn now; 0: nothing
	WhyNot       string `json:"why_not,omitempty"` // too_little, day_limit, no_bank
	BankLast4    string `json:"bank_last4"`        // empty: not verified
	NextWeeklyOn string `json:"next_weekly_on"`    // the next free payout, YYYY-MM-DD; empty when off
	// The most a rider can take in advance now; 0 with the reason why not.
	AdvanceMinPaise int64         `json:"advance_min_paise"`
	AdvanceMaxPaise int64         `json:"advance_max_paise"`
	AdvanceWhyNot   string        `json:"advance_why_not,omitempty"` // off, no_bank, open, withdraw_first, cash_first, too_new, too_little
	AdvanceFrom     string        `json:"advance_from,omitempty"`    // too_new: the first day, YYYY-MM-DD
	Payouts         []RiderPayout `json:"payouts"`                   // newest first
}

func dayStart(t time.Time) time.Time {
	t = t.In(kolkata)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, kolkata)
}

// limits works out what the rider can take now. bank may be empty.
func (s *Service) limits(ctx context.Context, q *ledgerdb.Queries, rider uuid.UUID, bank Billing, now time.Time) (*RiderMoney, error) {
	r := s.RiderPayRules(ctx)
	sum, err := riderSummary(ctx, q, rider)
	if err != nil {
		return nil, err
	}
	out := &RiderMoney{RiderSummary: *sum, FeePaise: r.InstantFeePaise, MinPaise: r.InstantMinPaise, BankLast4: bank.BankLast4, AdvanceMinPaise: r.AdvanceMinTakenPaise}
	if r.WeeklyOn {
		out.NextWeeklyOn = WeekStart(now).AddDate(0, 0, 7).Format(time.DateOnly)
	}
	today, err := q.InstantToday(ctx, ledgerdb.InstantTodayParams{RiderID: rider, Since: dayStart(now)})
	if err != nil {
		return nil, err
	}
	left := r.InstantDayPaise - today.AmountPaise
	switch {
	case bank.BankLast4 == "":
		out.WhyNot = "no_bank"
	case int(today.Times) >= r.InstantDayTimes || left < r.InstantMinPaise:
		out.WhyNot = "day_limit"
	case sum.NetPaise < r.InstantMinPaise:
		out.WhyNot = "too_little"
	default:
		out.MaxPaise = min(sum.NetPaise, left)
	}

	e, err := q.RiderEarned(ctx, ledgerdb.RiderEarnedParams{Since: now.AddDate(0, 0, -28), PayableCode: accRiderPayable(rider).Code})
	if err != nil {
		return nil, err
	}
	from := dayStart(e.FirstAt).AddDate(0, 0, r.AdvanceAfterDays)
	most := min(r.AdvanceMaxPaise, e.EarnedPaise/4*r.AdvancePct/100) / 1000 * 1000 // whole ₹10s
	switch {
	case !r.AdvanceOn:
		out.AdvanceWhyNot = "off"
	case bank.BankLast4 == "":
		out.AdvanceWhyNot = "no_bank"
	case sum.AdvancePaise > 0:
		out.AdvanceWhyNot = "open"
	case sum.NetPaise >= r.InstantMinPaise: // or an advance would be a withdrawal without the fee
		out.AdvanceWhyNot = "withdraw_first"
	case sum.NetPaise < 0: // they already hold more of our money than we owe them
		out.AdvanceWhyNot = "cash_first"
	case now.Before(from):
		out.AdvanceWhyNot, out.AdvanceFrom = "too_new", from.Format(time.DateOnly)
	case most < r.AdvanceMinTakenPaise:
		out.AdvanceWhyNot = "too_little"
	default:
		out.AdvanceMaxPaise = most
	}
	return out, nil
}

// RiderMoneyFor is the withdraw screen with past payouts.
func (s *Service) RiderMoneyFor(ctx context.Context, rider uuid.UUID, now time.Time) (*RiderMoney, error) {
	bank, err := s.bankOf(ctx, rider)
	if err != nil && !errors.Is(err, errNoBank) {
		return nil, err
	}
	out, err := s.limits(ctx, s.q, rider, bank, now)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRiderPayouts(ctx, rider)
	if err != nil {
		return nil, err
	}
	out.Payouts = riderPayoutsOf(rows)
	return out, nil
}

// repayAdvance uses what we owe the rider, beyond the cash they hold, to pay
// an advance back. Called with the rider locked.
func (s *Service) repayAdvance(ctx context.Context, q *ledgerdb.Queries, rider uuid.UUID, fresh map[string]int64) error {
	sum, err := riderSummary(ctx, q, rider)
	if err != nil {
		return err
	}
	p := min(sum.AdvancePaise, sum.EarnedPaise-sum.CashInHandPaise)
	if p <= 0 {
		return nil
	}
	_, err = s.postTx(ctx, q, KindRiderAdvanceRepaid, uuid.New(), "Advance paid back from earnings",
		[]Line{dr(accRiderPayable(rider), p), cr(accRiderAdvance(rider), p)}, fresh)
	return err
}

// moneyLines is the entry behind a payout.
func moneyLines(p ledgerdb.LedgerRiderPayout) (string, []Line) {
	if p.Kind == "advance" {
		return KindRiderAdvance, []Line{dr(accRiderAdvance(p.RiderID), p.AmountPaise), cr(accBank, p.PayPaise)}
	}
	gst := p.FeePaise - (p.FeePaise*100+59)/118 // the fee includes 18%
	return KindRiderPaid, []Line{dr(accRiderPayable(p.RiderID), p.AmountPaise), cr(accBank, p.PayPaise), cr(accWithdrawFees, p.FeePaise-gst), cr(accGST, gst)}
}

// begin checks and books a payout under the rider's lock. An id already used
// by this rider returns that payout with again = true.
func (s *Service) begin(ctx context.Context, p ledgerdb.InsertRiderPayoutParams, bank Billing, check func(*RiderMoney) error, now time.Time) (row ledgerdb.LedgerRiderPayout, again bool, err error) {
	fresh := map[string]int64{}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockRiderPay(ctx, p.RiderID); err != nil {
			return err
		}
		if old, err := q.GetRiderPayout(ctx, p.ID); err == nil {
			if old.RiderID != p.RiderID {
				return errNotFound
			}
			row, again = old, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		m, err := s.limits(ctx, q, p.RiderID, bank, now)
		if err != nil {
			return err
		}
		if err := check(m); err != nil {
			return err
		}
		if p.Kind == "weekly" {
			p.AmountPaise = m.NetPaise
		}
		p.PayPaise, p.BankLast4, p.CreatedAt = p.AmountPaise-p.FeePaise, bank.BankLast4, now
		if row, err = q.InsertRiderPayout(ctx, p); err != nil {
			return err
		}
		if p.Kind != "advance" {
			if err := s.repayAdvance(ctx, q, p.RiderID, fresh); err != nil {
				return err
			}
		}
		kind, lines := moneyLines(row)
		_, err = s.postTx(ctx, q, kind, row.ID, "Rider payout ("+row.Kind+")", lines, fresh)
		return err
	})
	if err == nil {
		s.remember(fresh)
	}
	return row, again, err
}

// send asks the bank to pay. A refusal gives the money back; no answer leaves
// the payout as sending, to be asked again.
func (s *Service) send(ctx context.Context, p ledgerdb.LedgerRiderPayout, bank Billing, now time.Time) (ledgerdb.LedgerRiderPayout, error) {
	ref, err := s.payer.Pay(ctx, p.ID, bank, p.PayPaise)
	switch {
	case err == nil:
		if _, err := s.q.MarkRiderPayoutPaid(ctx, ledgerdb.MarkRiderPayoutPaidParams{ID: p.ID, Reference: ref, PaidAt: &now}); err != nil {
			return p, err
		}
	case errors.Is(err, ErrPayoutRefused):
		why := trimFailure(strings.TrimPrefix(err.Error(), ErrPayoutRefused.Error()+": "))
		s.log.Warn("ledger: rider payout refused", "payout", p.ID, "err", err)
		if err := s.giveBack(ctx, p, why); err != nil {
			return p, err
		}
	default:
		s.log.Error("ledger: rider payout has no answer yet", "payout", p.ID, "err", err)
	}
	return s.q.GetRiderPayout(ctx, p.ID)
}

func (s *Service) giveBack(ctx context.Context, p ledgerdb.LedgerRiderPayout, why string) error {
	fresh := map[string]int64{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.MarkRiderPayoutFailed(ctx, ledgerdb.MarkRiderPayoutFailedParams{ID: p.ID, Failure: why})
		if err != nil || n == 0 {
			return err // someone else settled it
		}
		_, lines := moneyLines(p)
		for i := range lines {
			lines[i].Paise = -lines[i].Paise
		}
		_, err = s.postTx(ctx, q, KindRiderReturned, p.ID, "Bank refused the payout", lines, fresh)
		return err
	})
	if err == nil {
		s.remember(fresh)
	}
	return err
}

// take is a rider's own request: a withdrawal or an advance.
func (s *Service) take(ctx context.Context, p ledgerdb.InsertRiderPayoutParams, check func(*RiderMoney) error, now time.Time) (*RiderPayout, error) {
	if p.ID == uuid.Nil {
		return nil, &Error{http.StatusBadRequest, "invalid_request", "send an id made for this request"}
	}
	bank, err := s.bankOf(ctx, p.RiderID)
	if err != nil {
		return nil, err
	}
	row, again, err := s.begin(ctx, p, bank, check, now)
	if err != nil {
		return nil, err
	}
	if !again {
		if row, err = s.send(ctx, row, bank, now); err != nil {
			return nil, err
		}
	}
	if row.Status == "failed" {
		return nil, errBankNo
	}
	out := riderPayoutOf(row)
	return &out, nil
}

// Withdraw pays a rider part of what they have earned now, for the fee.
func (s *Service) Withdraw(ctx context.Context, rider, id uuid.UUID, amount int64, now time.Time) (*RiderPayout, error) {
	p := ledgerdb.InsertRiderPayoutParams{ID: id, RiderID: rider, Kind: "instant", AmountPaise: amount, FeePaise: s.RiderPayRules(ctx).InstantFeePaise}
	return s.take(ctx, p, func(m *RiderMoney) error {
		switch {
		case m.WhyNot == "day_limit":
			return errDayLimit
		case amount < m.MinPaise:
			return errTooLittle
		case amount > m.MaxPaise:
			return errTooMuch
		}
		return nil
	}, now)
}

// Advance lends a rider a small amount that their next earnings pay back.
func (s *Service) Advance(ctx context.Context, rider, id uuid.UUID, amount int64, now time.Time) (*RiderPayout, error) {
	return s.take(ctx, ledgerdb.InsertRiderPayoutParams{ID: id, RiderID: rider, Kind: "advance", AmountPaise: amount}, func(m *RiderMoney) error {
		switch {
		case m.AdvanceWhyNot != "":
			return errAdvanceOff
		case amount < m.AdvanceMinPaise:
			return errTooLittle
		case amount > m.AdvanceMaxPaise:
			return errTooMuch
		}
		return nil
	}, now)
}

// errNothingDue skips a rider whose balance changed since the list was read.
var errNothingDue = errors.New("nothing due")

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// PayRidersWeekly pays everyone what we owe them for free, once in the week
// that holds now. A crash half way is picked up by the next run.
func (s *Service) PayRidersWeekly(ctx context.Context, now time.Time) (int, error) {
	r := s.RiderPayRules(ctx)
	monday := pgDate(WeekStart(now))
	if _, err := s.q.GetRiderRun(ctx, monday); err == nil {
		return 0, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	due, err := s.q.RidersToPay(ctx, ledgerdb.RidersToPayParams{PeriodStart: monday, MinPaise: r.WeeklyMinPaise})
	if err != nil {
		return 0, err
	}
	banks := map[uuid.UUID]Billing{}
	if len(due) > 0 && s.riders != nil {
		ids := make([]uuid.UUID, len(due))
		for i, d := range due {
			ids[i] = d.OwnerID.UUID
		}
		if banks, err = s.riders.Banks(ctx, ids); err != nil {
			return 0, err
		}
	}
	paid := 0
	for _, d := range due {
		bank, ok := banks[d.OwnerID.UUID]
		if !ok {
			continue // not verified any more; what we owe stays on the books
		}
		p := ledgerdb.InsertRiderPayoutParams{ID: uuid.New(), RiderID: d.OwnerID.UUID, Kind: "weekly", PeriodStart: monday}
		row, _, err := s.begin(ctx, p, bank, func(m *RiderMoney) error {
			if m.NetPaise < r.WeeklyMinPaise {
				return errNothingDue
			}
			return nil
		}, now)
		if errors.Is(err, errNothingDue) || isUnique(err) {
			continue
		}
		if err != nil {
			return paid, err
		}
		if row, err = s.send(ctx, row, bank, now); err != nil {
			return paid, err
		}
		if row.Status == "paid" {
			paid++
		}
	}
	if err := s.q.InsertRiderRun(ctx, ledgerdb.InsertRiderRunParams{PeriodStart: monday, Payouts: int32(paid)}); err != nil {
		return paid, err
	}
	s.log.Info("ledger: riders paid for the week", "monday", monday.Time.Format(time.DateOnly), "payouts", paid)
	return paid, nil
}

// RiderPayWork is one pass of the background work: Monday's payouts from 06:00
// India time, advances paid back from new earnings, and payouts the bank never
// answered.
func (s *Service) RiderPayWork(ctx context.Context, now time.Time) error {
	if s.RiderPayRules(ctx).WeeklyOn && !now.Before(WeekStart(now).Add(6*time.Hour)) {
		if _, err := s.PayRidersWeekly(ctx, now); err != nil {
			return err
		}
	}
	open, err := s.q.RidersWithAdvance(ctx)
	if err != nil {
		return err
	}
	for _, r := range open {
		fresh := map[string]int64{}
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if err := q.LockRiderPay(ctx, r.UUID); err != nil {
				return err
			}
			return s.repayAdvance(ctx, q, r.UUID, fresh)
		})
		if err != nil {
			return err
		}
		s.remember(fresh)
	}
	before := now.Add(-2 * time.Minute)
	stuck, err := s.q.ClaimSendingRiderPayouts(ctx, ledgerdb.ClaimSendingRiderPayoutsParams{Now: &now, Before: &before})
	if err != nil || len(stuck) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(stuck))
	for i, p := range stuck {
		ids[i] = p.RiderID
	}
	banks, err := s.riders.Banks(ctx, ids)
	if err != nil {
		return err
	}
	for _, p := range stuck {
		if bank, ok := banks[p.RiderID]; ok {
			if _, err := s.send(ctx, p, bank, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// RunRiderPay does the background work every tick.
func (s *Service) RunRiderPay(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		if err := s.RiderPayWork(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.log.Error("ledger: rider pay", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// AdminRiderPay is finance's list for a week.
type AdminRiderPay struct {
	Payouts []RiderPayout `json:"payouts"`
	// The week's totals, whatever the filter.
	PaidPaise     int64 `json:"paid_paise"`
	FeePaise      int64 `json:"fee_paise"`
	Sending       int   `json:"sending"`
	AdvancesPaise int64 `json:"advances_paise"` // lent and not paid back yet, all riders
}

// AdminRiderPayouts lists a week's payouts.
func (s *Service) AdminRiderPayouts(ctx context.Context, week time.Time, status, kind string) (*AdminRiderPay, error) {
	from := WeekStart(week)
	to := from.AddDate(0, 0, 7)
	rows, err := s.q.AdminRiderPayouts(ctx, ledgerdb.AdminRiderPayoutsParams{Since: from, Until: to,
		Status: pgtype.Text{String: status, Valid: status != ""}, Kind: pgtype.Text{String: kind, Valid: kind != ""}})
	if err != nil {
		return nil, err
	}
	sum, err := s.q.RiderPaySummary(ctx, ledgerdb.RiderPaySummaryParams{Since: from, Until: to})
	if err != nil {
		return nil, err
	}
	lent, err := s.q.AdvancesOut(ctx)
	if err != nil {
		return nil, err
	}
	out := riderPayoutsOf(rows)
	if s.riders != nil && len(out) > 0 {
		ids := make([]uuid.UUID, len(out))
		for i, p := range out {
			ids[i] = p.RiderID
		}
		names, err := s.riders.Banks(ctx, ids)
		if err != nil {
			s.log.Warn("ledger: rider names", "err", err) // the list is still useful without them
		}
		for i := range out {
			out[i].RiderName = names[out[i].RiderID].BankHolder
		}
	}
	return &AdminRiderPay{Payouts: out, PaidPaise: sum.PaidPaise, FeePaise: sum.FeePaise, Sending: int(sum.Sending), AdvancesPaise: lent}, nil
}

// ---------- HTTP ----------

func (h *Handler) riderMoney(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.RiderMoneyFor(r.Context(), caller(r), time.Now())
	h.reply(w, out, err)
}

func caller(r *http.Request) uuid.UUID {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	return id
}

func (h *Handler) riderTake(do func(context.Context, uuid.UUID, uuid.UUID, int64, time.Time) (*RiderPayout, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID          uuid.UUID `json:"id"`
			AmountPaise int64     `json:"amount_paise"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send an id and an amount")
			return
		}
		out, err := do(r.Context(), caller(r), in.ID, in.AmountPaise, time.Now())
		h.reply(w, out, err)
	}
}

func (h *Handler) riderPayRoutes(r chi.Router) {
	r.Get("/v1/ledger/rider/money", h.riderMoney)
	r.Post("/v1/ledger/rider/withdrawals", h.riderTake(h.svc.Withdraw))
	r.Post("/v1/ledger/rider/advances", h.riderTake(h.svc.Advance))
}

func (h *Handler) adminRiderPayouts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	week := time.Now()
	if v := q.Get("week"); v != "" {
		t, err := time.ParseInLocation(time.DateOnly, v, kolkata)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "week is a date like 2026-12-21")
			return
		}
		week = t
	}
	out, err := h.svc.AdminRiderPayouts(r.Context(), week, q.Get("status"), q.Get("kind"))
	h.reply(w, out, err)
}

func (h *Handler) getRiderPay(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.RiderPayRules(r.Context()))
}

// putRiderPay merges the fields sent into the saved rules.
func (h *Handler) putRiderPay(w http.ResponseWriter, r *http.Request) {
	v := h.svc.RiderPayRules(r.Context())
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "send the rider pay rules as JSON")
		return
	}
	err := h.svc.riderPay.Put(r.Context(), v, caller(r))
	if errors.Is(err, settings.ErrInvalid) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		return
	}
	h.reply(w, h.svc.RiderPayRules(r.Context()), err)
}
