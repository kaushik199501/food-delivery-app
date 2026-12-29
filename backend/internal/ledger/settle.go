package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
)

// Weekly restaurant settlements (#25).
//
// Every delivered order, compensation and penalty leaves a restaurant line
// (book.go). Once a week (Monday to Sunday, India time) the run ties each
// restaurant's open lines to a payout: sales less commission and its GST,
// plus adjustments, less TDS (and TCS, normally 0). A week that comes to
// nothing or less is carried into the next one. Each payout is also our
// commission invoice to the restaurant (one gapless number series per
// financial year). Sending it to the bank books
//
//	restaurant_payout  Dr restaurant payable (net), Cr bank (pay), Cr TDS payable, Cr TCS payable

var kolkata = func() *time.Location {
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return l
}()

// WeekStart is the Monday (India time) of the week holding t.
func WeekStart(t time.Time) time.Time {
	t = t.In(kolkata)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, kolkata)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// financialYear is "2627" for April 2026 to March 2027.
func financialYear(d time.Time) string {
	y := d.Year()
	if d.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%02d%02d", y%100, (y+1)%100)
}

// pgDate stores the calendar date of t (in its own time zone) in a SQL date.
func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: utcDate(t), Valid: true} }

var (
	errWeekNotOver = &Error{http.StatusConflict, "week_not_over", "that week isn't over yet; payouts are made for finished weeks"}
	errAlreadyRun  = &Error{http.StatusConflict, "already_run", "payouts for that week were already made"}
	errNoPayout    = &Error{http.StatusNotFound, "not_found", "no such payout"}
	errPaidAlready = &Error{http.StatusConflict, "already_paid", "this payout was already paid"}
)

// RunResult says what a payout run made.
type RunResult struct {
	PeriodStart string `json:"period_start"`
	Payouts     int    `json:"payouts"`
	PayPaise    int64  `json:"pay_paise"`
	// Restaurants whose week came to nothing or less: carried to next week.
	Carried int `json:"carried"`
}

// RunPayouts makes the payouts for the week starting on weekStart (a Monday).
func (s *Service) RunPayouts(ctx context.Context, weekStart time.Time, by *uuid.UUID, now time.Time) (*RunResult, error) {
	weekStart = WeekStart(weekStart)
	end := weekStart.AddDate(0, 0, 7)
	if now.Before(end) {
		return nil, errWeekNotOver
	}
	fin := s.finance.Get(ctx)
	open, err := s.q.OpenTotals(ctx, ledgerdb.OpenTotalsParams{Before: end})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(open))
	for i, o := range open {
		ids[i] = o.RestaurantID
	}
	billing := map[uuid.UUID]Billing{}
	if len(ids) > 0 && s.restaurants != nil {
		if billing, err = s.restaurants.Billing(ctx, ids); err != nil {
			return nil, fmt.Errorf("ledger: billing details: %w", err)
		}
	}
	today := now.In(kolkata)
	invoiceDate := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	res := &RunResult{PeriodStart: weekStart.Format(time.DateOnly)}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		runBy := uuid.NullUUID{}
		if by != nil {
			runBy = uuid.NullUUID{UUID: *by, Valid: true}
		}
		if _, err := q.InsertPayoutRun(ctx, ledgerdb.InsertPayoutRunParams{PeriodStart: pgDate(weekStart), RunBy: runBy}); errors.Is(err, pgx.ErrNoRows) {
			return errAlreadyRun
		} else if err != nil {
			return err
		}
		for _, o := range open {
			b, ok := billing[o.RestaurantID]
			if !ok {
				b = Billing{RestaurantID: o.RestaurantID, Name: "Restaurant " + o.RestaurantID.String()[:8]}
			}
			id := uuid.New()
			t, err := q.SettleLines(ctx, ledgerdb.SettleLinesParams{PayoutID: uuid.NullUUID{UUID: id, Valid: true}, RestaurantID: o.RestaurantID, Before: end})
			if err != nil {
				return err
			}
			tds, tcs := withheld(fin, b, t.FoodPaise)
			pay := t.NetPaise - tds - tcs
			if pay <= 0 {
				res.Carried++
				if err := q.UnsettleLines(ctx, uuid.NullUUID{UUID: id, Valid: true}); err != nil {
					return err
				}
				continue
			}
			fy := financialYear(invoiceDate)
			n, err := q.NextInvoiceNumber(ctx, fy)
			if err != nil {
				return err
			}
			snap, _ := json.Marshal(b)
			if _, err := q.InsertPayout(ctx, ledgerdb.InsertPayoutParams{
				ID: id, RestaurantID: o.RestaurantID, PeriodStart: pgDate(weekStart), PeriodEnd: pgDate(end.AddDate(0, 0, -1)),
				Orders: t.Orders, FoodPaise: t.FoodPaise, FoodGstPaise: t.FoodGstPaise, CommissionPaise: t.CommissionPaise,
				CommissionGstPaise: t.CommissionGstPaise, AdsPaise: t.AdsPaise, AdsGstPaise: t.AdsGstPaise, AdjustmentsPaise: t.AdjustmentsPaise, NetPaise: t.NetPaise,
				TdsPaise: tds, TcsPaise: tcs, PayPaise: pay,
				InvoiceNo: fmt.Sprintf("%s/%s/%06d", fin.InvoicePrefix, fy, n), InvoiceDate: pgDate(invoiceDate), Billing: snap,
			}); err != nil {
				return err
			}
			res.Payouts++
			res.PayPaise += pay
		}
		return q.SetPayoutRunCount(ctx, ledgerdb.SetPayoutRunCountParams{PeriodStart: pgDate(weekStart), Payouts: int32(res.Payouts)})
	})
	if err != nil {
		return nil, err
	}
	s.log.Info("ledger: payout run", "week", res.PeriodStart, "payouts", res.Payouts, "pay_paise", res.PayPaise, "carried", res.Carried)
	return res, nil
}

// withheld works out TDS (income tax on the gross food sold; the higher rate
// without a PAN) and TCS.
func withheld(f Finance, b Billing, foodPaise int64) (tds, tcs int64) {
	if foodPaise <= 0 {
		return 0, 0
	}
	rate := f.TDSBasisPoints
	if !b.HasPAN {
		rate = f.TDSNoPANBasisPoints
	}
	return pct(foodPaise, rate), pct(foodPaise, f.TCSBasisPoints)
}

// SendResult says how a batch of payouts went.
type SendResult struct {
	Paid   int   `json:"paid"`
	Failed int   `json:"failed"`
	Paise  int64 `json:"paid_paise"`
}

// SendPayouts sends ready payouts (and, with retry, failed ones) to the bank.
// id limits it to one payout.
func (s *Service) SendPayouts(ctx context.Context, id *uuid.UUID, retry bool) (*SendResult, error) {
	statuses := []string{"ready"}
	if retry {
		statuses = append(statuses, "failed")
	}
	p := ledgerdb.ClaimPayoutsParams{Statuses: statuses}
	if id != nil {
		p.ID = uuid.NullUUID{UUID: *id, Valid: true}
	}
	claimed, err := s.q.ClaimPayouts(ctx, p)
	if err != nil {
		return nil, err
	}
	out := &SendResult{}
	for _, po := range claimed {
		var b Billing
		_ = json.Unmarshal(po.Billing, &b)
		// Bank details may have changed since the run: use today's.
		if s.restaurants != nil {
			if now, err := s.restaurants.Billing(ctx, []uuid.UUID{po.RestaurantID}); err == nil {
				if nb, ok := now[po.RestaurantID]; ok {
					b.BankHolder, b.BankLast4, b.BankIFSC = nb.BankHolder, nb.BankLast4, nb.BankIFSC
				}
			}
		}
		ref, err := s.payer.Pay(ctx, po.ID, b, po.PayPaise)
		if err != nil {
			out.Failed++
			msg := strings.TrimPrefix(err.Error(), ErrPayoutRefused.Error()+": ")
			if !errors.Is(err, ErrPayoutRefused) {
				msg = "the bank could not be reached; try again"
			}
			s.log.Warn("ledger: payout failed", "payout", po.ID, "err", err)
			if err := s.q.MarkPayoutFailed(ctx, ledgerdb.MarkPayoutFailedParams{ID: po.ID, Failure: trimFailure(msg)}); err != nil {
				return out, err
			}
			continue
		}
		if err := s.markPaid(ctx, po.ID, ref); err != nil {
			return out, err
		}
		out.Paid++
		out.Paise += po.PayPaise
	}
	return out, nil
}

func trimFailure(m string) string {
	if len(m) > 300 {
		return m[:300]
	}
	return m
}

// MarkPaid records a payout made outside the app (a bank transfer) by its UTR.
func (s *Service) MarkPaid(ctx context.Context, id uuid.UUID, reference string) error {
	po, err := s.q.GetPayout(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoPayout
	}
	if err != nil {
		return err
	}
	if po.Status == "paid" {
		return errPaidAlready
	}
	return s.markPaid(ctx, id, reference)
}

// markPaid flips the payout to paid and books it, in one transaction.
func (s *Service) markPaid(ctx context.Context, id uuid.UUID, reference string) error {
	fresh := map[string]int64{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		po, err := q.MarkPayoutPaid(ctx, ledgerdb.MarkPayoutPaidParams{ID: id, Reference: reference})
		if errors.Is(err, pgx.ErrNoRows) {
			return errPaidAlready
		}
		if err != nil {
			return err
		}
		_, err = s.postTx(ctx, q, KindRestaurantPayout, po.ID, "Payout "+po.InvoiceNo+" ("+reference+")", []Line{
			dr(accRestaurant(po.RestaurantID), po.NetPaise),
			cr(accBank, po.PayPaise),
			cr(accTDSPayable, po.TdsPaise),
			cr(accTCSPayable, po.TcsPaise),
		}, fresh)
		return err
	})
	if err == nil {
		s.remember(fresh)
	}
	return err
}

// RunScheduler makes last week's payouts every Monday from 06:00 India time
// (when the finance setting auto_run is on) and sends them when auto_send
// is on. Safe on many instances: each week runs once.
func (s *Service) RunScheduler(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		s.scheduledRun(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) scheduledRun(ctx context.Context, now time.Time) {
	fin := s.finance.Get(ctx)
	if !fin.AutoRun {
		return
	}
	this := WeekStart(now)
	if now.Before(this.Add(6 * time.Hour)) {
		return
	}
	last := this.AddDate(0, 0, -7)
	if _, err := s.q.GetPayoutRun(ctx, pgDate(last)); err == nil {
		return
	}
	res, err := s.RunPayouts(ctx, last, nil, now)
	var e *Error
	if errors.As(err, &e) && e.Code == "already_run" {
		return
	}
	if err != nil {
		s.log.Error("ledger: scheduled payout run", "err", err)
		return
	}
	if fin.AutoSend && res.Payouts > 0 {
		if _, err := s.SendPayouts(ctx, nil, false); err != nil {
			s.log.Error("ledger: scheduled payout send", "err", err)
		}
	}
}
