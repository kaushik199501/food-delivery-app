package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

type fakeOrders struct {
	mu            sync.Mutex
	assigned      map[uuid.UUID]uuid.UUID
	undeliverable map[uuid.UUID]uuid.UUID
	fail          error
}

func (f *fakeOrders) Undeliverable(_ context.Context, orderID, riderID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.undeliverable == nil {
		f.undeliverable = map[uuid.UUID]uuid.UUID{}
	}
	f.undeliverable[orderID] = riderID
	return f.fail
}

func (f *fakeOrders) Unassign(_ context.Context, orderID, riderID uuid.UUID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.assigned[orderID] != riderID {
		return errors.New("not this rider's order")
	}
	delete(f.assigned, orderID)
	return f.fail
}

func (f *fakeOrders) Assign(_ context.Context, orderID, riderID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	if f.assigned == nil {
		f.assigned = map[uuid.UUID]uuid.UUID{}
	}
	f.assigned[orderID] = riderID
	return nil
}

type fakePub struct {
	mu     sync.Mutex
	topics []string
	msgs   []map[string]any
}

func (p *fakePub) Publish(_ context.Context, topic, _ string, v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.topics = append(p.topics, topic)
	p.msgs = append(p.msgs, v.(map[string]any))
	return nil
}

// last returns the newest message on topic.
func (p *fakePub) last(topic string) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.topics) - 1; i >= 0; i-- {
		if p.topics[i] == topic {
			return p.msgs[i]
		}
	}
	return nil
}

type fixture struct {
	svc    *Service
	orders *fakeOrders
	pub    *fakePub
	mr     *miniredis.Miniredis
	clock  *time.Time
	pool   *pgxpool.Pool
}

// Park Street restaurant, delivery about 2.4 km away.
const (
	pLat, pLng = 22.5535, 88.3520
	dLat, dLng = 22.5750, 88.3560
)

func setup(t *testing.T) *fixture {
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
	const wipe = `TRUNCATE dispatch.jobs, dispatch.riders, dispatch.cash_deposits, dispatch.incentives, dispatch.incentive_awards,
		dispatch.sos_alerts, dispatch.outbox, dispatch.shifts, dispatch.boosts, dispatch.risk_cases CASCADE; DELETE FROM dispatch.settings WHERE key = 'rider_rules'`
	if _, err := pool.Exec(ctx, wipe); err != nil {
		t.Fatal(err)
	}
	// Don't leave fake jobs behind for a dispatch service running on the same database.
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), wipe) })
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	f := &fixture{orders: &fakeOrders{}, pub: &fakePub{}, mr: mr, pool: pool}
	now := time.Now()
	f.clock = &now
	f.svc = NewService(pool, NewFleet(rdb, time.Minute), f.orders, f.pub, DefaultRules(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.svc.now = func() time.Time { return *f.clock }
	return f
}

// verified gives a rider finished documents, as the KYC screen would.
func (f *fixture) verified(t *testing.T, id uuid.UUID) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`INSERT INTO dispatch.riders (rider_id, full_name, kyc_status) VALUES ($1, 'Test Rider', 'verified') ON CONFLICT DO NOTHING`, id); err != nil {
		t.Fatal(err)
	}
}

func accepted(id uuid.UUID) OrderEvent {
	return OrderEvent{
		OrderID: id, Code: "ABC-123", Status: "accepted", CustomerID: uuid.New(), RestaurantID: uuid.New(),
		RestaurantLat: pLat, RestaurantLng: pLng, DeliveryLat: dLat, DeliveryLng: dLng,
	}
}

// online puts a rider metersNorth of the restaurant (roughly).
func (f *fixture) online(t *testing.T, metersNorth float64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	f.verified(t, id)
	if _, err := f.svc.GoOnline(context.Background(), id, pLat+metersNorth/111000, pLng); err != nil {
		t.Fatal(err)
	}
	return id
}

func offerIDs(t *testing.T, s *Service, rider uuid.UUID) []uuid.UUID {
	t.Helper()
	os, err := s.Offers(context.Background(), rider)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(os))
	for i, o := range os {
		ids[i] = o.OrderID
	}
	return ids
}

func TestBroadcastFirstAcceptWins(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	near, mid, far, tooFar := f.online(t, 300), f.online(t, 1200), f.online(t, 2500), f.online(t, 6000)
	order := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(order)); err != nil {
		t.Fatal(err)
	}
	// Redelivered event must not open a second job or re-send offers.
	if err := f.svc.HandleOrderEvent(ctx, accepted(order)); err != nil {
		t.Fatal(err)
	}
	for _, r := range []uuid.UUID{near, mid, far} {
		if got := offerIDs(t, f.svc, r); len(got) != 1 || got[0] != order {
			t.Fatalf("rider within 3 km should see the offer, got %v", got)
		}
	}
	if got := offerIDs(t, f.svc, tooFar); len(got) != 0 {
		t.Fatalf("rider 6 km away should not see round 1, got %v", got)
	}
	offers, _ := f.svc.Offers(ctx, near)
	if offers[0].PayoutPaise < 3000 || offers[0].TripM < 2000 || offers[0].PickupM < 250 || offers[0].PickupM > 350 {
		t.Fatalf("offer details look wrong: %+v", offers[0])
	}

	// Two riders accept at the same moment: exactly one wins.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, r := range []uuid.UUID{mid, far} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.svc.Accept(ctx, r, order)
		}()
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, errOfferGone) {
			t.Fatalf("loser should get offer_gone, got %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("want exactly one winner, got %d (%v)", wins, errs)
	}
	winner := f.orders.assigned[order]
	if winner != mid && winner != far {
		t.Fatalf("orders service told the wrong rider: %v", winner)
	}
	if got := offerIDs(t, f.svc, near); len(got) != 0 {
		t.Fatalf("other riders' offers should close, got %v", got)
	}
	if _, err := f.svc.Accept(ctx, near, order); !errors.Is(err, errOfferGone) {
		t.Fatalf("late accept: want offer_gone, got %v", err)
	}
	home, err := f.svc.Home(ctx, winner)
	if err != nil || home.BusyOrderID == nil || *home.BusyOrderID != order || !home.Online {
		t.Fatalf("winner should be online and busy: %+v %v", home, err)
	}

	// While on the trip, each location ping is published for the tracking map.
	if _, err := f.svc.GoOnline(ctx, winner, pLat+0.001, pLng); err != nil {
		t.Fatal(err)
	}
	if m := f.pub.last(TopicRiderLocation); m == nil || m["order_id"] != order {
		t.Fatalf("no rider location published: %v", m)
	}
	if m := f.pub.last(TopicOffersChanged); m == nil || m["reason"] != "taken" {
		t.Fatalf("losing riders weren't told: %v", m)
	}

	// A busy rider gets no new offers.
	order2 := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(order2)); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, winner); len(got) != 0 {
		t.Fatalf("busy rider got an offer: %v", got)
	}

	// Customer can track the rider; a stranger can't.
	job, _ := f.svc.q.GetJob(ctx, order)
	pos, err := f.svc.PositionFor(ctx, Viewer{CustomerID: job.CustomerID}, order)
	if err != nil || pos.RiderID == nil || *pos.RiderID != winner || pos.Lat == nil {
		t.Fatalf("customer position: %+v %v", pos, err)
	}
	if _, err := f.svc.PositionFor(ctx, Viewer{CustomerID: uuid.New()}, order); !errors.Is(err, errForbidden) {
		t.Fatalf("stranger: want forbidden, got %v", err)
	}

	// Delivery frees the rider and books the payout.
	ev := accepted(order)
	ev.Status = "delivered"
	ev.RiderID = &winner
	if err := f.svc.HandleOrderEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	home, _ = f.svc.Home(ctx, winner)
	if home.BusyOrderID != nil || home.TodayTrips != 1 || home.TodayPayoutPaise != offers[0].PayoutPaise {
		t.Fatalf("after delivery: %+v", home)
	}
	trips, _ := f.svc.Trips(ctx, winner)
	if len(trips) != 1 || trips[0].Status != "delivered" {
		t.Fatalf("trips: %+v", trips)
	}
}

func TestRoundsWidenAndDeclineExpedites(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	near := f.online(t, 500)
	far := f.online(t, 4500) // outside round 1 (3 km), inside round 2 (5 km)
	order := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(order)); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, far); len(got) != 0 {
		t.Fatal("far rider should wait for round 2")
	}
	// Nothing is due before the offer runs out.
	if err := f.svc.DueRounds(ctx); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, far); len(got) != 0 {
		t.Fatal("round 2 went out early")
	}
	// Declining the only open offer starts round 2 at once.
	if err := f.svc.Decline(ctx, near, order); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DueRounds(ctx); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, far); len(got) != 1 {
		t.Fatalf("far rider should get round 2, got %v", got)
	}
	if got := offerIDs(t, f.svc, near); len(got) != 0 {
		t.Fatalf("declined rider shouldn't be re-offered while others exist, got %v", got)
	}

	// Round 2 runs out (clock moves past the TTL): the job goes back to
	// whoever is nearby, including riders who passed earlier.
	*f.clock = f.clock.Add(31 * time.Second)
	f.mr.FastForward(31 * time.Second)
	if _, err := f.svc.GoOnline(ctx, near, pLat+500.0/111000, pLng); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GoOnline(ctx, far, pLat+4500.0/111000, pLng); err != nil {
		t.Fatal(err)
	}
	// The DB clock is real time, so expire round 2's offers directly.
	if _, err := f.svc.pool.Exec(ctx, `UPDATE dispatch.offers SET expires_at = now() - interval '1 second' WHERE order_id = $1`, order); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DueRounds(ctx); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, near); len(got) != 1 {
		t.Fatalf("round 3 should re-offer to nearby riders, got %v", got)
	}
}

func TestCancelClosesOffersAndFailedAssignReleases(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a, b := f.online(t, 200), f.online(t, 400)
	order := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(order)); err != nil {
		t.Fatal(err)
	}
	// Orders refuses (e.g. it was cancelled a moment ago): job goes back to searching.
	f.orders.fail = errOfferGone
	if _, err := f.svc.Accept(ctx, a, order); !errors.Is(err, errOfferGone) {
		t.Fatalf("want offer_gone, got %v", err)
	}
	if home, _ := f.svc.Home(ctx, a); home.BusyOrderID != nil {
		t.Fatal("rider must not stay busy after a failed assign")
	}
	job, _ := f.svc.q.GetJob(ctx, order)
	if job.Status != "searching" || job.RiderID.Valid {
		t.Fatalf("job should be released: %+v", job)
	}
	f.orders.fail = nil

	ev := accepted(order)
	ev.Status = "cancelled"
	if err := f.svc.HandleOrderEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, b); len(got) != 0 {
		t.Fatalf("cancelled order still offered: %v", got)
	}
	if _, err := f.svc.Accept(ctx, b, order); !errors.Is(err, errOfferGone) {
		t.Fatalf("accept after cancel: want offer_gone, got %v", err)
	}

	// Going offline removes a rider from the next order's round.
	if _, err := f.svc.GoOffline(ctx, b); err != nil {
		t.Fatal(err)
	}
	order2 := uuid.New()
	if err := f.svc.HandleOrderEvent(ctx, accepted(order2)); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, b); len(got) != 0 {
		t.Fatalf("offline rider got an offer: %v", got)
	}
	if got := offerIDs(t, f.svc, a); len(got) != 1 {
		t.Fatalf("online rider should get the offer: %v", got)
	}
}

func TestRiderGoesStaleWithoutPings(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	r := f.online(t, 300)
	f.mr.FastForward(61 * time.Second)
	if err := f.svc.HandleOrderEvent(ctx, accepted(uuid.New())); err != nil {
		t.Fatal(err)
	}
	if got := offerIDs(t, f.svc, r); len(got) != 0 {
		t.Fatalf("rider with no ping for a minute got an offer: %v", got)
	}
	if home, _ := f.svc.Home(ctx, r); home.Online {
		t.Fatal("stale rider should show offline")
	}
}
