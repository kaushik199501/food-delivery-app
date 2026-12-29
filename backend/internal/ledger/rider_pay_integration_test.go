package ledger

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeRiders map[uuid.UUID]Billing

func (f fakeRiders) Banks(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]Billing, error) {
	out := map[uuid.UUID]Billing{}
	for _, id := range ids {
		if b, ok := f[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

// moodyBank answers what the test says, or like the test bank.
type moodyBank struct{ err error }

func (m *moodyBank) Pay(ctx context.Context, id uuid.UUID, b Billing, paise int64) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	return SimPayer{}.Pay(ctx, id, b, paise)
}

var goodBank = Billing{BankHolder: "Ravi Mondal", BankLast4: "4321", BankIFSC: "SBIN0001234"}

func earn(t *testing.T, s *Service, rider uuid.UUID, paise int64) {
	t.Helper()
	if err := s.HandleMoneyEvent(context.Background(), MoneyEvent{Kind: "incentive", Ref: uuid.New(), RiderID: rider, AmountPaise: paise, Memo: "Bonus"}); err != nil {
		t.Fatal(err)
	}
}

func money(t *testing.T, s *Service, rider uuid.UUID, now time.Time) RiderMoney {
	t.Helper()
	m, err := s.RiderMoneyFor(context.Background(), rider, now)
	if err != nil {
		t.Fatal(err)
	}
	return *m
}

func TestWithdraw(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	rider, now := trips.rider, time.Now()
	riders, bank := fakeRiders{}, &moodyBank{}
	s.SetRiders(riders)
	s.payer = bank
	r := s.RiderPayRules(ctx)
	r.WeeklyOn = false
	if err := s.riderPay.Put(ctx, r, uuid.New()); err != nil {
		t.Fatal(err)
	}

	// A cash order: ₹52 earned, ₹601.40 of our cash in their pocket.
	e := order("cod", rider)
	e.Status = "delivered"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if m := money(t, s, rider, now); m.WhyNot != "no_bank" || m.MaxPaise != 0 {
		t.Fatalf("no documents: %+v", m)
	}
	if _, err := s.Withdraw(ctx, rider, uuid.New(), 10000, now); !errors.Is(err, errNoBank) {
		t.Fatalf("no bank: %v", err)
	}
	riders[rider] = goodBank
	if m := money(t, s, rider, now); m.WhyNot != "too_little" || m.BankLast4 != "4321" || m.AdvanceWhyNot != "cash_first" {
		t.Fatalf("holds more cash than earned: %+v", m)
	}
	earn(t, s, rider, 100000)
	free := int64(100000 + 5200 - 60140)
	if m := money(t, s, rider, now); m.MaxPaise != free || m.NetPaise != free {
		t.Fatalf("can take %+v, want %d", m, free)
	}
	for amount, want := range map[int64]error{9999: errTooLittle, free + 1: errTooMuch, -5: errTooLittle} {
		if _, err := s.Withdraw(ctx, rider, uuid.New(), amount, now); !errors.Is(err, want) {
			t.Fatalf("%d: %v", amount, err)
		}
	}

	// ₹200 for a ₹5 fee; the same request twice is one payout.
	id := uuid.New()
	for range 2 {
		p, err := s.Withdraw(ctx, rider, id, 20000, now)
		if err != nil || p.Status != "paid" || p.PayPaise != 19500 || p.Reference == "" {
			t.Fatalf("withdraw: %+v %v", p, err)
		}
	}
	if _, err := s.Withdraw(ctx, uuid.New(), id, 20000, now); err == nil {
		t.Fatal("another rider reused the id")
	}
	if got := balance(t, s, accBank.Code); got != -19500 {
		t.Fatalf("bank %d", got)
	}
	if fee, gst := balance(t, s, accWithdrawFees.Code), balance(t, s, accGST.Code); fee != 424 || gst != 3140+1872+76 {
		t.Fatalf("fee %d gst %d", fee, gst)
	}

	// The bank says no: everything goes back.
	now = now.Add(time.Millisecond)
	bank.err = ErrPayoutRefused
	if _, err := s.Withdraw(ctx, rider, uuid.New(), 10000, now); !errors.Is(err, errBankNo) {
		t.Fatalf("refused: %v", err)
	}
	if m := money(t, s, rider, now); m.NetPaise != free-20000 || m.Payouts[0].Status != "failed" || balance(t, s, accBank.Code) != -19500 {
		t.Fatalf("after a refusal: %+v", m)
	}

	now = now.Add(time.Millisecond)
	// The bank doesn't answer: the money stays booked and is asked for again.
	bank.err = errors.New("timeout")
	p, err := s.Withdraw(ctx, rider, uuid.New(), 10000, now)
	if err != nil || p.Status != "sending" {
		t.Fatalf("no answer: %+v %v", p, err)
	}
	bank.err = nil
	if err := s.RiderPayWork(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if m := money(t, s, rider, now); m.Payouts[0].Status != "sending" {
		t.Fatalf("asked again too soon: %+v", m.Payouts[0])
	}
	if err := s.RiderPayWork(ctx, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if m := money(t, s, rider, now); m.Payouts[0].Status != "paid" || m.NetPaise != free-30000 {
		t.Fatalf("asked again: %+v", m)
	}

	// Ten at once: the lock lets through only what there is, and three a day.
	earn(t, s, rider, 100000)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 10 {
		wg.Go(func() {
			if _, err := s.Withdraw(ctx, rider, uuid.New(), 10000, now); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if m := money(t, s, rider, now); ok != 1 || m.WhyNot != "day_limit" { // two went through before
		t.Fatalf("%d went through: %+v", ok, m)
	}
	trial(t, s)
}

func TestWeeklyRiderPay(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	refused := goodBank
	refused.BankLast4 = "0000"
	s.SetRiders(fakeRiders{a: goodBank, b: goodBank, c: refused})
	earn(t, s, a, 250000)
	earn(t, s, b, 4000) // under ₹50: waits
	earn(t, s, c, 90000)
	earn(t, s, d, 90000) // documents not verified

	monday := WeekStart(time.Now().AddDate(0, 0, 7))
	if err := s.RiderPayWork(ctx, monday.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if m := money(t, s, a, monday); len(m.Payouts) != 0 {
		t.Fatalf("paid before 06:00: %+v", m.Payouts)
	}
	for range 2 {
		if err := s.RiderPayWork(ctx, monday.Add(7*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	m := money(t, s, a, monday.Add(8*time.Hour))
	if len(m.Payouts) != 1 || m.Payouts[0].Kind != "weekly" || m.Payouts[0].PayPaise != 250000 || m.Payouts[0].FeePaise != 0 || m.NetPaise != 0 {
		t.Fatalf("weekly: %+v", m)
	}
	if m.NextWeeklyOn != monday.AddDate(0, 0, 7).Format(time.DateOnly) {
		t.Fatalf("next: %s", m.NextWeeklyOn)
	}
	if m := money(t, s, b, monday); m.NetPaise != 4000 || len(m.Payouts) != 0 {
		t.Fatalf("small amounts wait: %+v", m)
	}
	if m := money(t, s, c, monday); m.NetPaise != 90000 || m.Payouts[0].Status != "failed" || m.Payouts[0].Failure == "" {
		t.Fatalf("refused: %+v", m)
	}
	if m := money(t, s, d, monday); m.NetPaise != 90000 || len(m.Payouts) != 0 {
		t.Fatalf("not verified: %+v", m)
	}
	list, err := s.AdminRiderPayouts(ctx, monday, "paid", "")
	if err != nil || len(list.Payouts) != 1 || list.Payouts[0].RiderName != "Ravi Mondal" || list.PaidPaise != 250000 {
		t.Fatalf("admin: %+v %v", list, err)
	}
	trial(t, s)
}

func TestAdvance(t *testing.T) {
	s, _, pool := setup(t)
	ctx := context.Background()
	rider, now := uuid.New(), time.Now()
	s.SetRiders(fakeRiders{rider: goodBank})
	earn(t, s, rider, 5000)
	if m := money(t, s, rider, now); m.AdvanceWhyNot != "too_new" || m.AdvanceFrom != dayStart(now).AddDate(0, 0, 28).Format(time.DateOnly) {
		t.Fatalf("first day: %+v", m)
	}
	r := s.RiderPayRules(ctx)
	r.AdvanceAfterDays, r.WeeklyOn = 0, false
	if err := s.riderPay.Put(ctx, r, uuid.New()); err != nil {
		t.Fatal(err)
	}
	earn(t, s, rider, 995000)
	if m := money(t, s, rider, now); m.AdvanceWhyNot != "withdraw_first" {
		t.Fatalf("a way around the fee: %+v", m)
	}
	for range 2 { // everything earned goes out, in two withdrawals of ₹5,000
		if _, err := s.Withdraw(ctx, rider, uuid.New(), 500000, now); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE ledger.rider_payouts SET created_at = created_at - interval '1 day'`); err != nil {
			t.Fatal(err)
		}
	}
	// ₹10,000 in four weeks: 30% of an average week is ₹750.
	if m := money(t, s, rider, now); m.AdvanceMaxPaise != 75000 || m.AdvanceWhyNot != "" {
		t.Fatalf("limit: %+v", m)
	}
	if _, err := s.Advance(ctx, rider, uuid.New(), 75001, now); !errors.Is(err, errTooMuch) {
		t.Fatalf("over the limit: %v", err)
	}
	p, err := s.Advance(ctx, rider, uuid.New(), 50000, now)
	if err != nil || p.PayPaise != 50000 || p.FeePaise != 0 {
		t.Fatalf("advance: %+v %v", p, err)
	}
	if _, err := s.Advance(ctx, rider, uuid.New(), 10000, now); !errors.Is(err, errAdvanceOff) {
		t.Fatalf("second advance: %v", err)
	}
	if m := money(t, s, rider, now); m.AdvancePaise != 50000 || m.NetPaise != -50000 || m.AdvanceWhyNot != "open" {
		t.Fatalf("after: %+v", m)
	}
	// The next ₹300 and ₹400 pay it back; ₹200 is left to withdraw.
	earn(t, s, rider, 30000)
	if err := s.RiderPayWork(ctx, now); err != nil {
		t.Fatal(err)
	}
	if m := money(t, s, rider, now); m.AdvancePaise != 20000 || m.EarnedPaise != 0 {
		t.Fatalf("partly back: %+v", m)
	}
	earn(t, s, rider, 40000)
	if p, err := s.Withdraw(ctx, rider, uuid.New(), 20000, now); err != nil || p.Status != "paid" {
		t.Fatalf("withdraw past the advance: %+v %v", p, err)
	}
	if m := money(t, s, rider, now); m.AdvancePaise != 0 || m.EarnedPaise != 0 || m.AdvanceWhyNot == "open" {
		t.Fatalf("paid back: %+v", m)
	}
	trial(t, s)
}
