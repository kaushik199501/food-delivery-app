package payments

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments/paymentsdb"
)

// Mismatch kinds.
const (
	MissingAtGateway = "missing_at_gateway" // we think it was paid; the gateway has no such payment
	MissingHere      = "missing_here"       // the gateway took money we have no record of
	AmountDiffers    = "amount_differs"
)

// ReconItem is one payment that doesn't match.
type ReconItem struct {
	Kind              string     `json:"kind"`
	ProviderPaymentID string     `json:"provider_payment_id"`
	OrderID           *uuid.UUID `json:"order_id,omitempty"`
	OursPaise         *int64     `json:"ours_paise,omitempty"`
	TheirsPaise       *int64     `json:"theirs_paise,omitempty"`
}

// ReconRun is one day's comparison.
type ReconRun struct {
	Day         string      `json:"day"` // YYYY-MM-DD, Kolkata
	RanAt       time.Time   `json:"ran_at"`
	OursCount   int32       `json:"ours_count"`
	OursPaise   int64       `json:"ours_paise"`
	TheirsCount int32       `json:"theirs_count"`
	TheirsPaise int64       `json:"theirs_paise"`
	Matched     int32       `json:"matched"`
	Mismatches  int32       `json:"mismatches"`
	Items       []ReconItem `json:"items,omitempty"`
}

// compare matches our captured payments with the gateway's by payment id.
func compare(ours []paymentsdb.PaymentsPayment, theirs []GatewayPayment) (matched int32, items []ReconItem) {
	byID := map[string]GatewayPayment{}
	for _, t := range theirs {
		byID[t.ProviderPaymentID] = t
	}
	seen := map[string]bool{}
	for _, o := range ours {
		id := o.ProviderPaymentID.String
		seen[id] = true
		oid, amt := o.OrderID, o.AmountPaise
		t, ok := byID[id]
		switch {
		case !ok:
			items = append(items, ReconItem{Kind: MissingAtGateway, ProviderPaymentID: id, OrderID: &oid, OursPaise: &amt})
		case t.AmountPaise != o.AmountPaise:
			ta := t.AmountPaise
			items = append(items, ReconItem{Kind: AmountDiffers, ProviderPaymentID: id, OrderID: &oid, OursPaise: &amt, TheirsPaise: &ta})
		default:
			matched++
		}
	}
	for _, t := range theirs {
		if !seen[t.ProviderPaymentID] {
			ta := t.AmountPaise
			items = append(items, ReconItem{Kind: MissingHere, ProviderPaymentID: t.ProviderPaymentID, TheirsPaise: &ta})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].ProviderPaymentID < items[j].ProviderPaymentID
	})
	return matched, items
}

// dayBounds is the Kolkata calendar day holding t, as [from, to).
func dayBounds(t time.Time) (time.Time, time.Time) {
	k := t.In(Kolkata)
	from := time.Date(k.Year(), k.Month(), k.Day(), 0, 0, 0, 0, Kolkata)
	return from, from.AddDate(0, 0, 1)
}

// Reconcile compares one Kolkata day and saves the result (a re-run replaces it).
func (s *Service) Reconcile(ctx context.Context, day time.Time) (ReconRun, error) {
	from, to := dayBounds(day)
	ours, err := s.q.CapturedBetween(ctx, paymentsdb.CapturedBetweenParams{FromTime: &from, ToTime: &to})
	if err != nil {
		return ReconRun{}, err
	}
	theirs, err := s.provider.Captured(ctx, from, to)
	if err != nil {
		return ReconRun{}, err
	}
	matched, items := compare(ours, theirs)
	run := ReconRun{Day: from.Format(time.DateOnly), RanAt: time.Now(), OursCount: int32(len(ours)), TheirsCount: int32(len(theirs)),
		Matched: matched, Mismatches: int32(len(items)), Items: items}
	for _, o := range ours {
		run.OursPaise += o.AmountPaise
	}
	for _, t := range theirs {
		run.TheirsPaise += t.AmountPaise
	}
	d := pgtype.Date{Time: time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SaveReconRun(ctx, paymentsdb.SaveReconRunParams{Day: d, OursCount: run.OursCount, OursPaise: run.OursPaise,
			TheirsCount: run.TheirsCount, TheirsPaise: run.TheirsPaise, Matched: run.Matched, Mismatches: run.Mismatches}); err != nil {
			return err
		}
		if err := q.ClearReconItems(ctx, d); err != nil {
			return err
		}
		rows := make([]paymentsdb.InsertReconItemsParams, len(items))
		for i, it := range items {
			rows[i] = paymentsdb.InsertReconItemsParams{Day: d, Kind: it.Kind, ProviderPaymentID: it.ProviderPaymentID}
			if it.OrderID != nil {
				rows[i].OrderID = uuid.NullUUID{UUID: *it.OrderID, Valid: true}
			}
			if it.OursPaise != nil {
				rows[i].OursPaise = pgtype.Int8{Int64: *it.OursPaise, Valid: true}
			}
			if it.TheirsPaise != nil {
				rows[i].TheirsPaise = pgtype.Int8{Int64: *it.TheirsPaise, Valid: true}
			}
		}
		_, err := q.InsertReconItems(ctx, rows)
		return err
	})
	if run.Mismatches > 0 {
		s.log.Warn("payments: reconciliation found mismatches", "day", run.Day, "count", run.Mismatches)
	}
	return run, err
}

// dailyRecon runs yesterday's reconciliation once, after 02:00 Kolkata
// (gateways publish the day's report overnight).
func (s *Service) dailyRecon(ctx context.Context, now time.Time) error {
	k := now.In(Kolkata)
	if k.Hour() < 2 {
		return nil
	}
	y := k.AddDate(0, 0, -1)
	d := pgtype.Date{Time: time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
	if _, err := s.q.GetReconRun(ctx, d); !errors.Is(err, pgx.ErrNoRows) {
		return err // done already (nil) or a real error
	}
	// One server runs it: the others see the lock taken and skip.
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var got bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('payments.recon'))`).Scan(&got); err != nil || !got {
			return err
		}
		_, err := s.Reconcile(ctx, y)
		return err
	})
}

func runView(r paymentsdb.PaymentsReconRun) ReconRun {
	return ReconRun{Day: r.Day.Time.Format(time.DateOnly), RanAt: r.RanAt, OursCount: r.OursCount, OursPaise: r.OursPaise,
		TheirsCount: r.TheirsCount, TheirsPaise: r.TheirsPaise, Matched: r.Matched, Mismatches: r.Mismatches}
}

// ReconRuns lists the last 60 days that were reconciled.
func (s *Service) ReconRuns(ctx context.Context) ([]ReconRun, error) {
	rows, err := s.q.ListReconRuns(ctx)
	out := make([]ReconRun, len(rows))
	for i, r := range rows {
		out[i] = runView(r)
	}
	return out, err
}

// ReconDay is one day with its mismatches.
func (s *Service) ReconDay(ctx context.Context, day time.Time) (ReconRun, error) {
	d := pgtype.Date{Time: time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
	r, err := s.q.GetReconRun(ctx, d)
	if err != nil {
		return ReconRun{}, err
	}
	items, err := s.q.ListReconItems(ctx, d)
	if err != nil {
		return ReconRun{}, err
	}
	out := runView(r)
	out.Items = make([]ReconItem, len(items))
	for i, it := range items {
		v := ReconItem{Kind: it.Kind, ProviderPaymentID: it.ProviderPaymentID}
		if it.OrderID.Valid {
			id := it.OrderID.UUID
			v.OrderID = &id
		}
		if it.OursPaise.Valid {
			n := it.OursPaise.Int64
			v.OursPaise = &n
		}
		if it.TheirsPaise.Valid {
			n := it.TheirsPaise.Int64
			v.TheirsPaise = &n
		}
		out.Items[i] = v
	}
	return out, nil
}
