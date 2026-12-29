package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

type fakeTrips struct {
	rider  uuid.UUID
	payout int64
	err    error
}

func (f *fakeTrips) Payout(context.Context, uuid.UUID) (uuid.UUID, int64, error) {
	return f.rider, f.payout, f.err
}

func setup(t *testing.T) (*Service, *fakeTrips, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// Postings are append-only, so the test clears them with the trigger off.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE ledger.postings DISABLE TRIGGER postings_append_only;
		TRUNCATE ledger.postings, ledger.entries, ledger.accounts, ledger.rejected_events, ledger.restaurant_lines, ledger.payouts, ledger.payout_runs, ledger.invoice_counters, ledger.settings, ledger.rider_payouts, ledger.rider_runs RESTART IDENTITY;
		ALTER TABLE ledger.postings ENABLE TRIGGER postings_append_only;`); err != nil {
		t.Fatal(err)
	}
	trips := &fakeTrips{rider: uuid.New(), payout: 3200}
	return NewService(pool, trips, DefaultRules(), slog.New(slog.NewTextHandler(io.Discard, nil))), trips, pool
}

// A ₹520 biryani order: ₹25 delivery, ₹5 platform fee, ₹31.40 GST, ₹20 tip.
func order(method string, rider uuid.UUID) OrderEvent {
	return OrderEvent{
		OrderID: uuid.New(), Code: "K7P-2QX", CustomerID: uuid.New(), RestaurantID: uuid.New(), RiderID: &rider,
		ItemsTotalPaise: 52000, DeliveryFeePaise: 2500, PlatformFeePaise: 500, TaxPaise: 3140, TipPaise: 2000,
		TotalPaise: 60140, PaymentMethod: method, PaymentStatus: "paid",
	}
}

func balance(t *testing.T, s *Service, code string) int64 {
	t.Helper()
	all, err := s.AllBalances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range all {
		if b.Code == code {
			return b.BalancePaise
		}
	}
	return 0
}

func trial(t *testing.T, s *Service) {
	t.Helper()
	sum, err := s.TrialBalance(context.Background())
	if err != nil || sum != 0 {
		t.Fatalf("trial balance %d %v", sum, err)
	}
}

func TestOnlineOrderLifecycle(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	e := order("online", trips.rider)
	e.Status = "placed"
	for range 2 { // replayed event books once
		if err := s.HandleOrderEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, s, accPrepaid(e.CustomerID).Code); got != 60140 {
		t.Fatalf("prepaid after capture = %d", got)
	}
	if got := balance(t, s, accGateway.Code); got != 60140 {
		t.Fatalf("gateway after capture = %d", got)
	}

	e.Status = "delivered"
	for range 2 {
		if err := s.HandleOrderEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	// Commission 20% of 520 = 104, GST on it 18.72; restaurant gets 397.28.
	want := map[string]int64{
		accPrepaid(e.CustomerID).Code:      0,
		accGateway.Code:                    60140,
		accRestaurant(e.RestaurantID).Code: 39728,
		accCommission.Code:                 10400,
		accGST.Code:                        3140 + 1872,
		accDeliveryFees.Code:               2500,
		accPlatformFees.Code:               500,
		accRiderPayable(trips.rider).Code:  2000 + 3200, // tip + trip pay
		accRiderPayouts.Code:               3200,
		accRiderCash(trips.rider).Code:     0,
		accDiscounts.Code:                  0,
	}
	for code, w := range want {
		if got := balance(t, s, code); got != w {
			t.Errorf("%s = %d, want %d", code, got, w)
		}
	}
	trial(t, s)

	lines, err := s.OrderEntries(ctx, e.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, l := range lines {
		kinds[l.EntryKind] = true
	}
	if len(kinds) != 3 || !kinds[KindPaymentCaptured] || !kinds[KindOrderDelivered] || !kinds[KindRiderPayout] {
		t.Fatalf("entries for the order: %v", kinds)
	}

	rs, _ := s.Rider(ctx, trips.rider)
	if rs.EarnedPaise != 5200 || rs.CashInHandPaise != 0 || rs.NetPaise != 5200 {
		t.Fatalf("rider summary %+v", rs)
	}
	rest, _ := s.Restaurant(ctx, e.RestaurantID)
	if rest.PayablePaise != 39728 {
		t.Fatalf("restaurant summary %+v", rest)
	}
}

func TestCODRiderHoldsCash(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	e := order("cod", trips.rider)
	e.Status = "placed"
	e.PaymentStatus = "pending"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accGateway.Code); got != 0 {
		t.Fatalf("COD must not touch the gateway, got %d", got)
	}
	e.Status = "delivered"
	e.PaymentStatus = "paid"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.Rider(ctx, trips.rider)
	// Rider collected ₹601.40 cash and earned ₹52: owes us ₹549.40.
	if rs.CashInHandPaise != 60140 || rs.EarnedPaise != 5200 || rs.NetPaise != 5200-60140 {
		t.Fatalf("rider summary %+v", rs)
	}
	trial(t, s)
}

func TestRefundAndRetryAfterDispatchFailure(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	e := order("online", trips.rider)
	e.Status = "placed"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Status = "cancelled"
	e.PaymentStatus = "refunded"
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accGateway.Code); got != 0 {
		t.Fatalf("gateway after refund = %d", got)
	}
	if got := balance(t, s, accPrepaid(e.CustomerID).Code); got != 0 {
		t.Fatalf("prepaid after refund = %d", got)
	}

	// Dispatch down during delivery: the event fails (and is retried), the
	// delivered entry isn't doubled on the retry.
	d := order("cod", trips.rider)
	d.Status = "delivered"
	trips.err = errors.New("dispatch unreachable")
	if err := s.HandleOrderEvent(ctx, d); err == nil {
		t.Fatal("want an error while dispatch is down")
	}
	trips.err = nil
	if err := s.HandleOrderEvent(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accRiderCash(trips.rider).Code); got != 60140 {
		t.Fatalf("cash booked %d, want once", got)
	}
	if got := balance(t, s, accRiderPayouts.Code); got != 3200 {
		t.Fatalf("payout booked %d", got)
	}
	trial(t, s)
}

func TestLedgerRefusesBadEntries(t *testing.T) {
	s, _, pool := setup(t)
	ctx := context.Background()
	if _, err := s.Post(ctx, "test", uuid.New(), "", []Line{dr(accGateway, 100), cr(accCommission, 99)}); !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("want ErrUnbalanced, got %v", err)
	}
	// The database refuses an unbalanced entry even if code skips the check.
	if _, err := s.Post(ctx, "test", uuid.New(), "", []Line{dr(accGateway, 100), cr(accCommission, 100)}); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `
		WITH e AS (INSERT INTO ledger.entries (kind, order_id) VALUES ('test', gen_random_uuid()) RETURNING id)
		INSERT INTO ledger.postings (entry_id, account_id, amount_paise) SELECT e.id, 1, 500 FROM e`)
	if err == nil {
		t.Fatal("database accepted an unbalanced entry")
	}
	if _, err := pool.Exec(ctx, `UPDATE ledger.postings SET amount_paise = 1`); err == nil {
		t.Fatal("database allowed changing a posting")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM ledger.postings`); err == nil {
		t.Fatal("database allowed deleting postings")
	}
	trial(t, s)
}

func TestBadEventsAreParkedNotRetried(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	e := order("cod", trips.rider)
	e.Status = "delivered"
	e.ItemsTotalPaise = 0 // an old event without the bill
	b, _ := json.Marshal(e)
	if err := s.HandleMessage(ctx, "order.status_changed", b); err != nil {
		t.Fatalf("bad event should be parked, got %v", err)
	}
	if err := s.HandleMessage(ctx, "order.status_changed", []byte("not json")); err != nil {
		t.Fatalf("garbage should be parked, got %v", err)
	}
	rej, err := s.Rejected(ctx)
	if err != nil || len(rej) != 2 {
		t.Fatalf("rejected: %v %v", rej, err)
	}
	// An outage is not parked: it comes back so the message is retried.
	trips.err = errors.New("dispatch unreachable")
	good := order("cod", trips.rider)
	good.Status = "delivered"
	b, _ = json.Marshal(good)
	if err := s.HandleMessage(ctx, "order.status_changed", b); err == nil {
		t.Fatal("outage must be returned for retry")
	}
	trial(t, s)
}

// #21: a restaurant-funded ₹100 off the food plus platform-funded free
// delivery, with surge and small-cart fees on the bill.
func TestCouponAndExtraFees(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	e := order("online", trips.rider)
	e.Status = "delivered"
	e.SurgeFeePaise, e.SmallCartFeePaise = 2000, 1500
	e.DiscountPaise, e.RestaurantDiscountPaise = 12500, 10000 // ₹100 food off (restaurant) + ₹25 free delivery (platform)
	e.TotalPaise = 52000 + 2500 + 500 + 2000 + 1500 + 3140 + 2000 - 12500
	if err := s.HandleOrderEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	// The restaurant sold for 420: commission 84, GST on it 15.12, it gets 320.88.
	want := map[string]int64{
		accRestaurant(e.RestaurantID).Code: 32088,
		accCommission.Code:                 8400,
		accGST.Code:                        3140 + 1512,
		accDeliveryFees.Code:               2500 + 2000,
		accPlatformFees.Code:               500 + 1500,
		accDiscounts.Code:                  2500,
	}
	for code, w := range want {
		if got := balance(t, s, code); got != w {
			t.Errorf("%s = %d, want %d", code, got, w)
		}
	}
	trial(t, s)

	bad := order("online", trips.rider)
	bad.Status = "delivered"
	bad.RestaurantDiscountPaise = 100 // more than the discount
	if err := s.HandleOrderEvent(ctx, bad); !errors.Is(err, ErrBadEvent) {
		t.Fatalf("want ErrBadEvent, got %v", err)
	}
}

// #22: refund to the wallet, then the next order paid from it.
func TestWalletRefundAndPayment(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	first := order("online", trips.rider)
	first.Status = "placed"
	if err := s.HandleOrderEvent(ctx, first); err != nil {
		t.Fatal(err)
	}
	first.Status, first.PaymentStatus, first.RefundTo = "cancelled", "refunded", "wallet"
	if err := s.HandleOrderEvent(ctx, first); err != nil {
		t.Fatal(err)
	}
	wallet := accWallet(first.CustomerID).Code
	if got := balance(t, s, wallet); got != first.TotalPaise { // we owe it to the customer
		t.Fatalf("wallet after refund = %d", got)
	}
	if got := balance(t, s, accGateway.Code); got != first.TotalPaise {
		t.Fatalf("gateway keeps the money: %d", got)
	}

	second := order("wallet", trips.rider)
	second.CustomerID = first.CustomerID
	second.Status = "placed"
	if err := s.HandleOrderEvent(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, wallet); got != 0 {
		t.Fatalf("wallet after paying from it = %d", got)
	}
	if got := balance(t, s, accPrepaid(first.CustomerID).Code); got != second.TotalPaise {
		t.Fatalf("prepaid = %d", got)
	}
	trial(t, s)
}

func TestFailedOrders(t *testing.T) {
	s, trips, _ := setup(t)
	ctx := context.Background()
	rules := DefaultRules()

	// Customer cancelled after cooking: the payment is kept, the restaurant
	// is paid its share of the food.
	late := order("online", trips.rider)
	late.Status = "placed"
	if err := s.HandleOrderEvent(ctx, late); err != nil {
		t.Fatal(err)
	}
	late.Status, late.Fault, late.RestaurantCompensated = "cancelled", "customer", true
	for range 2 { // replays book nothing new
		if err := s.HandleOrderEvent(ctx, late); err != nil {
			t.Fatal(err)
		}
	}
	share := rules.SplitItems(late.ItemsTotalPaise - late.RestaurantDiscountPaise).RestaurantPaise
	if got := balance(t, s, accRestaurant(late.RestaurantID).Code); got != share {
		t.Fatalf("restaurant = %d, want %d", got, share)
	}
	if got := balance(t, s, accCancellationFees.Code); got != late.TotalPaise {
		t.Fatalf("kept = %d", got)
	}
	if got := balance(t, s, accPrepaid(late.CustomerID).Code); got != 0 {
		t.Fatalf("prepaid left = %d", got)
	}

	// Restaurant cancelled after accepting: full refund, penalty from its payable.
	bad := order("online", trips.rider)
	bad.Status = "placed"
	if err := s.HandleOrderEvent(ctx, bad); err != nil {
		t.Fatal(err)
	}
	bad.Status, bad.PaymentStatus, bad.Fault = "cancelled", "refunded", "restaurant"
	bad.RefundPaise, bad.RestaurantPenaltyPaise = bad.TotalPaise, 3000
	if err := s.HandleOrderEvent(ctx, bad); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accPenalties.Code); got != 3000 {
		t.Fatalf("penalties = %d", got)
	}
	if got := balance(t, s, accPrepaid(bad.CustomerID).Code); got != 0 {
		t.Fatalf("prepaid after refund = %d", got)
	}

	// A cash order the rider couldn't deliver: nothing to refund, but the
	// restaurant made the food, so we pay for it.
	cod := order("cod", trips.rider)
	cod.Status, cod.PaymentStatus, cod.Fault, cod.RestaurantCompensated = "cancelled", "pending", "rider", true
	if err := s.HandleOrderEvent(ctx, cod); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, accCancellationCosts.Code); got != share+rules.SplitItems(cod.ItemsTotalPaise-cod.RestaurantDiscountPaise).RestaurantPaise {
		t.Fatalf("cancellation costs = %d", got)
	}

	// A refund bigger than the order is refused.
	odd := order("online", trips.rider)
	odd.Status, odd.PaymentStatus, odd.RefundPaise = "cancelled", "refunded", odd.TotalPaise+1
	if err := s.HandleOrderEvent(ctx, odd); !errors.Is(err, ErrBadEvent) {
		t.Fatalf("oversized refund: %v", err)
	}
	trial(t, s)
}

// A pickup order (#36) has no rider, no trip pay and no delivery fee; a
// scheduled one (#35) is captured as soon as it is paid.
func TestScheduledPickup(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	e := order("wallet", uuid.New())
	e.RiderID, e.Fulfilment, e.DeliveryFeePaise, e.TipPaise = nil, "pickup", 0, 0
	e.TaxPaise, e.TotalPaise = 2690, 52000+500+2690
	for _, st := range []string{"scheduled", "placed", "delivered"} {
		e.Status = st
		if err := s.HandleOrderEvent(ctx, e); err != nil {
			t.Fatal(st, err)
		}
	}
	if got := balance(t, s, accPrepaid(e.CustomerID).Code); got != 0 {
		t.Errorf("prepaid left = %d", got)
	}
	if got := balance(t, s, accRestaurant(e.RestaurantID).Code); got != 39728 {
		t.Errorf("restaurant share = %d", got)
	}
	if got := balance(t, s, accRiderPayouts.Code); got != 0 {
		t.Errorf("trip pay = %d", got)
	}
	trial(t, s)

	e.OrderID, e.PaymentMethod = uuid.New(), "cod"
	if err := s.HandleOrderEvent(ctx, e); !errors.Is(err, ErrBadEvent) {
		t.Errorf("cash pickup: %v", err)
	}
}
