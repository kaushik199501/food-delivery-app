// Package dispatch finds a delivery partner for every accepted order.
//
// When an order is accepted, dispatch opens a job and offers it to the
// nearest free online riders (a "round"). The first rider to accept wins;
// the other offers close. If nobody accepts before the offers run out, the
// next round goes to more riders over a wider radius, and so on until
// someone accepts or the order ends.
package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Topic dispatch publishes on whenever a rider's offers change, so the
// realtime gateway can tell the rider app to refresh.
const TopicOffersChanged = "dispatch.offers_changed"

// TopicRiderLocation carries the position of a rider on a trip, keyed by
// order, so the customer's tracking screen can move the rider on the map.
const TopicRiderLocation = "dispatch.rider_location"

// Error is a failure the client can act on.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newErr(status int, code, msg string) *Error { return &Error{status, code, msg} }

var (
	errOfferGone   = newErr(http.StatusGone, "offer_gone", "this order was taken by someone else or the offer ran out")
	errBusy        = newErr(http.StatusConflict, "rider_busy", "finish your current delivery first")
	errNotFound    = newErr(http.StatusNotFound, "not_found", "no delivery partner for this order yet")
	errForbidden   = newErr(http.StatusForbidden, "forbidden", "you can't see this order")
	errBadLocation = newErr(http.StatusBadRequest, "invalid_request", "lat and lng must be a real location")
)

// Orders is the part of the order service dispatch calls.
type Orders interface {
	Assign(ctx context.Context, orderID, riderID uuid.UUID) error
}

// Publisher sends a JSON message. Nil means don't publish.
type Publisher interface {
	Publish(ctx context.Context, topic, key string, v any) error
}

// Service runs dispatch.
type Service struct {
	pool   *pgxpool.Pool
	q      *dispatchdb.Queries
	fleet  *Fleet
	orders Orders
	pub    Publisher
	rules  Rules                     // built-in defaults
	tuning *settings.Store[Settings] // the admin's changes on top
	log    *slog.Logger
	now    func() time.Time
}

// NewService wires dispatch. pub may be nil.
// rules are the built-in defaults; an admin's saved settings override them,
// re-read every 30 s.
func NewService(pool *pgxpool.Pool, fleet *Fleet, orders Orders, pub Publisher, rules Rules, log *slog.Logger) *Service {
	q := dispatchdb.New(pool)
	tuning := settings.New("dispatch", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, dispatchdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}, func() Settings { return SettingsOf(rules) }, 30*time.Second, log)
	return &Service{pool: pool, q: q, fleet: fleet, orders: orders, pub: pub, rules: rules, tuning: tuning, log: log, now: time.Now}
}

// Rules in force now.
func (s *Service) Rules(ctx context.Context) Rules { return s.tuning.Get(ctx).Apply(s.rules) }

// Settings is the admin-managed part of the rules.
func (s *Service) Settings(ctx context.Context) Settings { return s.tuning.Get(ctx) }

// SetSettings saves an admin's change.
func (s *Service) SetSettings(ctx context.Context, v Settings, by uuid.UUID) error {
	err := s.tuning.Put(ctx, v, by)
	if errors.Is(err, settings.ErrInvalid) {
		return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": ")}
	}
	return err
}

// OrderEvent is the subset of the orders service's event dispatch reads.
type OrderEvent struct {
	OrderID       uuid.UUID  `json:"order_id"`
	Code          string     `json:"code"`
	Status        string     `json:"status"`
	CustomerID    uuid.UUID  `json:"customer_id"`
	RestaurantID  uuid.UUID  `json:"restaurant_id"`
	RiderID       *uuid.UUID `json:"rider_id,omitempty"`
	RestaurantLat float64    `json:"restaurant_lat"`
	RestaurantLng float64    `json:"restaurant_lng"`
	DeliveryLat   float64    `json:"delivery_lat"`
	DeliveryLng   float64    `json:"delivery_lng"`
}

// HandleOrderEvent reacts to an order change. Safe to call more than once
// with the same event.
func (s *Service) HandleOrderEvent(ctx context.Context, e OrderEvent) error {
	switch e.Status {
	case "accepted", "ready":
		if e.RiderID != nil {
			return nil
		}
		return s.open(ctx, e)
	case "delivered":
		return s.finish(ctx, e.OrderID, "delivered")
	case "cancelled", "rejected":
		return s.finish(ctx, e.OrderID, "cancelled")
	}
	return nil
}

func (s *Service) open(ctx context.Context, e OrderEvent) error {
	trip := geo.DistanceM(e.RestaurantLat, e.RestaurantLng, e.DeliveryLat, e.DeliveryLng)
	job, err := s.q.CreateJob(ctx, dispatchdb.CreateJobParams{
		OrderID: e.OrderID, OrderCode: e.Code, CustomerID: e.CustomerID, RestaurantID: e.RestaurantID,
		PickupLat: e.RestaurantLat, PickupLng: e.RestaurantLng, DropLat: e.DeliveryLat, DropLng: e.DeliveryLng,
		TripM: int32(trip), PayoutPaise: s.Rules(ctx).Payout(trip),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already open
	}
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.round(ctx, s.q.WithTx(tx), job)
	})
}

func (s *Service) finish(ctx context.Context, orderID uuid.UUID, outcome string) error {
	var job dispatchdb.DispatchJob
	var riders []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		var err error
		job, err = qtx.FinishJob(ctx, dispatchdb.FinishJobParams{Status: outcome, OrderID: orderID})
		if err != nil {
			return err
		}
		if job.Status == "cancelled" {
			if riders, err = qtx.OfferedRiders(ctx, orderID); err != nil {
				return err
			}
		}
		return qtx.CloseOffers(ctx, dispatchdb.CloseOffersParams{Status: "expired", OrderID: orderID})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // no job, or already finished
	}
	if err != nil {
		return err
	}
	if job.RiderID.Valid {
		if err := s.fleet.ClearBusy(ctx, job.RiderID.UUID, orderID); err != nil {
			return err
		}
	}
	for _, r := range riders {
		s.notify(ctx, r, orderID, "closed")
	}
	return nil
}

// round sends the job to the next batch of riders. Runs in the caller's
// transaction with the job row locked (or freshly created).
func (s *Service) round(ctx context.Context, q *dispatchdb.Queries, job dispatchdb.DispatchJob) error {
	rules := s.Rules(ctx)
	if err := q.CloseOffers(ctx, dispatchdb.CloseOffersParams{Status: "expired", OrderID: job.OrderID}); err != nil {
		return err
	}
	offered, err := q.OfferedRiders(ctx, job.OrderID)
	if err != nil {
		return err
	}
	skip := make(map[uuid.UUID]bool, len(offered))
	for _, r := range offered {
		skip[r] = true
	}
	next := int(job.Round) + 1
	cands, err := s.fleet.Nearby(ctx, job.PickupLat, job.PickupLng, rules.Radius(next), rules.RidersPerRound, skip)
	if err != nil {
		return err
	}
	if len(cands) == 0 && len(offered) > 0 {
		// Everyone nearby has seen it once. Offer it again to the riders
		// who let it expire or declined, in case they're free now.
		cands, err = s.fleet.Nearby(ctx, job.PickupLat, job.PickupLng, rules.Radius(next), rules.RidersPerRound, nil)
		if err != nil {
			return err
		}
	}
	if err := q.StartRound(ctx, job.OrderID); err != nil {
		return err
	}
	expires := s.now().Add(rules.OfferTTL)
	for _, c := range cands {
		if err := q.ReOffer(ctx, dispatchdb.ReOfferParams{
			OrderID: job.OrderID, RiderID: c.RiderID, Round: int32(next), PickupM: int32(c.DistM), ExpiresAt: expires,
		}); err != nil {
			return err
		}
	}
	if len(cands) == 0 {
		s.log.Warn("dispatch: no riders nearby", "order_id", job.OrderID, "round", next, "radius_m", rules.Radius(next))
	}
	for _, c := range cands {
		s.notify(ctx, c.RiderID, job.OrderID, "offered")
	}
	return nil
}

// RunRounds starts the next round for every job whose offers ran out, every
// tick, until ctx ends.
func (s *Service) RunRounds(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.DueRounds(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("dispatch: rounds failed", "err", err)
			}
		}
	}
}

// DueRounds runs one pass of the retry loop. Several dispatch instances can
// run it at once: each job is locked by exactly one of them.
func (s *Service) DueRounds(ctx context.Context) error {
	before := s.now().Add(-s.Rules(ctx).OfferTTL)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		jobs, err := qtx.DueJobs(ctx, dispatchdb.DueJobsParams{Before: &before, MaxJobs: 50})
		if err != nil {
			return err
		}
		for _, j := range jobs {
			if err := s.round(ctx, qtx, j); err != nil {
				return err
			}
		}
		return nil
	})
}

// GoOnline records the rider's position and makes them available for offers.
// The rider app calls it again every few seconds while online.
func (s *Service) GoOnline(ctx context.Context, riderID uuid.UUID, lat, lng float64) (*RiderHome, error) {
	if !geo.Valid(lat, lng) {
		return nil, errBadLocation
	}
	if err := s.fleet.Ping(ctx, riderID, lat, lng); err != nil {
		return nil, err
	}
	home, err := s.Home(ctx, riderID)
	if err != nil {
		return nil, err
	}
	if home.BusyOrderID != nil && s.pub != nil {
		msg := map[string]any{"order_id": *home.BusyOrderID, "lat": lat, "lng": lng, "at": s.now()}
		if err := s.pub.Publish(ctx, TopicRiderLocation, home.BusyOrderID.String(), msg); err != nil {
			s.log.Warn("dispatch: location publish failed", "rider_id", riderID, "err", err)
		}
	}
	return home, nil
}

// GoOffline stops offers at once. A rider on a trip can still finish it.
func (s *Service) GoOffline(ctx context.Context, riderID uuid.UUID) (*RiderHome, error) {
	if err := s.fleet.Offline(ctx, riderID); err != nil {
		return nil, err
	}
	return s.Home(ctx, riderID)
}

// RiderHome is the rider app's home screen.
type RiderHome struct {
	RiderState
	TodayTrips       int32 `json:"today_trips"`
	TodayPayoutPaise int64 `json:"today_payout_paise"`
}

// ist is India Standard Time; "today" for earnings starts at midnight IST.
var ist = time.FixedZone("IST", 5*3600+1800)

// Home returns the rider's online state and today's earnings.
func (s *Service) Home(ctx context.Context, riderID uuid.UUID) (*RiderHome, error) {
	st, err := s.fleet.State(ctx, riderID)
	if err != nil {
		return nil, err
	}
	n := s.now().In(ist)
	midnight := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, ist)
	e, err := s.q.RiderEarnings(ctx, dispatchdb.RiderEarningsParams{RiderID: nullID(riderID), Since: &midnight})
	if err != nil {
		return nil, err
	}
	return &RiderHome{RiderState: st, TodayTrips: e.Trips, TodayPayoutPaise: e.PayoutPaise}, nil
}

// Offer is a job shown to one rider.
type Offer struct {
	OrderID     uuid.UUID `json:"order_id"`
	OrderCode   string    `json:"order_code"`
	PickupLat   float64   `json:"pickup_lat"`
	PickupLng   float64   `json:"pickup_lng"`
	DropLat     float64   `json:"drop_lat"`
	DropLng     float64   `json:"drop_lng"`
	PickupM     int32     `json:"pickup_m"`
	TripM       int32     `json:"trip_m"`
	PayoutPaise int64     `json:"payout_paise"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Offers lists the rider's open offers, newest first.
func (s *Service) Offers(ctx context.Context, riderID uuid.UUID) ([]Offer, error) {
	rows, err := s.q.ListRiderOffers(ctx, riderID)
	if err != nil {
		return nil, err
	}
	out := make([]Offer, len(rows))
	for i, r := range rows {
		out[i] = Offer{
			OrderID: r.OrderID, OrderCode: r.OrderCode, PickupLat: r.PickupLat, PickupLng: r.PickupLng,
			DropLat: r.DropLat, DropLng: r.DropLng, PickupM: r.PickupM, TripM: r.TripM, PayoutPaise: r.PayoutPaise,
			ExpiresAt: r.ExpiresAt,
		}
	}
	return out, nil
}

// Trip is an assigned or finished delivery.
type Trip struct {
	OrderID     uuid.UUID  `json:"order_id"`
	OrderCode   string     `json:"order_code"`
	Status      string     `json:"status"`
	TripM       int32      `json:"trip_m"`
	PayoutPaise int64      `json:"payout_paise"`
	AssignedAt  *time.Time `json:"assigned_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

func tripOf(j dispatchdb.DispatchJob) Trip {
	return Trip{OrderID: j.OrderID, OrderCode: j.OrderCode, Status: j.Status, TripM: j.TripM, PayoutPaise: j.PayoutPaise,
		AssignedAt: j.AssignedAt, FinishedAt: j.FinishedAt}
}

// Accept gives the order to the rider if nobody beat them to it.
func (s *Service) Accept(ctx context.Context, riderID, orderID uuid.UUID) (*Trip, error) {
	if _, err := s.q.GetOpenOffer(ctx, dispatchdb.GetOpenOfferParams{OrderID: orderID, RiderID: riderID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errOfferGone
		}
		return nil, err
	}
	st, err := s.fleet.State(ctx, riderID)
	if err != nil {
		return nil, err
	}
	if st.BusyOrderID != nil {
		return nil, errBusy
	}
	// The conditional update is the race: exactly one rider moves the job
	// from searching to assigned.
	job, err := s.q.ClaimJob(ctx, dispatchdb.ClaimJobParams{RiderID: nullID(riderID), OrderID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		_ = s.q.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "lost", OrderID: orderID, RiderID: riderID})
		return nil, errOfferGone
	}
	if err != nil {
		return nil, err
	}
	if err := s.orders.Assign(ctx, orderID, riderID); err != nil {
		// Hand the job back so another rider can take it.
		if rerr := s.q.ReleaseJob(ctx, dispatchdb.ReleaseJobParams{OrderID: orderID, RiderID: nullID(riderID)}); rerr != nil {
			s.log.Error("dispatch: release after failed assign", "order_id", orderID, "err", rerr)
		}
		var e *Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, err
	}
	var others []uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.q.WithTx(tx)
		if err := qtx.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "accepted", OrderID: orderID, RiderID: riderID}); err != nil {
			return err
		}
		var err error
		if others, err = qtx.OfferedRiders(ctx, orderID); err != nil {
			return err
		}
		return qtx.CloseOffers(ctx, dispatchdb.CloseOffersParams{Status: "lost", OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	if err := s.fleet.SetBusy(ctx, riderID, orderID); err != nil {
		return nil, err
	}
	for _, r := range others {
		if r != riderID {
			s.notify(ctx, r, orderID, "taken")
		}
	}
	t := tripOf(job)
	return &t, nil
}

// Decline drops the offer for this rider. If nobody else is still looking at
// it, the next round starts straight away.
func (s *Service) Decline(ctx context.Context, riderID, orderID uuid.UUID) error {
	if err := s.q.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "declined", OrderID: orderID, RiderID: riderID}); err != nil {
		return err
	}
	return s.q.ExpediteJob(ctx, orderID)
}

// AssignedTrip is what another service needs to know about an order's trip.
type AssignedTrip struct {
	Trip
	RiderID uuid.UUID `json:"rider_id"`
}

// TripFor returns the trip for an order once a rider has it (for the ledger).
func (s *Service) TripFor(ctx context.Context, orderID uuid.UUID) (*AssignedTrip, error) {
	job, err := s.q.GetJob(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if !job.RiderID.Valid {
		return nil, errNotFound
	}
	return &AssignedTrip{Trip: tripOf(job), RiderID: job.RiderID.UUID}, nil
}

// Trips lists the rider's recent deliveries with what each paid.
func (s *Service) Trips(ctx context.Context, riderID uuid.UUID) ([]Trip, error) {
	jobs, err := s.q.ListRiderTrips(ctx, dispatchdb.ListRiderTripsParams{RiderID: nullID(riderID), MaxTrips: 50})
	if err != nil {
		return nil, err
	}
	out := make([]Trip, len(jobs))
	for i, j := range jobs {
		out[i] = tripOf(j)
	}
	return out, nil
}

// RiderPosition is where the order's delivery partner is now.
type RiderPosition struct {
	OrderID   uuid.UUID  `json:"order_id"`
	Searching bool       `json:"searching"`
	RiderID   *uuid.UUID `json:"rider_id,omitempty"`
	Lat       *float64   `json:"lat,omitempty"`
	Lng       *float64   `json:"lng,omitempty"`
}

// Viewer says who is asking for a rider's position.
type Viewer struct {
	CustomerID   uuid.UUID
	RestaurantOK func(restaurantID uuid.UUID) bool
	Admin        bool
}

// PositionFor returns the live position of the rider on an order, for the
// customer who placed it, staff of the restaurant, or an admin.
func (s *Service) PositionFor(ctx context.Context, v Viewer, orderID uuid.UUID) (*RiderPosition, error) {
	job, err := s.q.GetJob(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	allowed := v.Admin || (v.CustomerID != uuid.Nil && v.CustomerID == job.CustomerID) ||
		(v.RestaurantOK != nil && v.RestaurantOK(job.RestaurantID))
	if !allowed {
		return nil, errForbidden
	}
	if job.Status == "searching" {
		return &RiderPosition{OrderID: orderID, Searching: true}, nil
	}
	if job.Status != "assigned" || !job.RiderID.Valid {
		return nil, errNotFound
	}
	lat, lng, ok, err := s.fleet.Position(ctx, job.RiderID.UUID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errNotFound
	}
	rid := job.RiderID.UUID
	return &RiderPosition{OrderID: orderID, RiderID: &rid, Lat: &lat, Lng: &lng}, nil
}

func (s *Service) notify(ctx context.Context, riderID, orderID uuid.UUID, reason string) {
	if s.pub == nil {
		return
	}
	msg := map[string]any{"rider_id": riderID, "order_id": orderID, "reason": reason, "at": s.now()}
	if err := s.pub.Publish(ctx, TopicOffersChanged, riderID.String(), msg); err != nil {
		// Best effort: the rider app also polls its offers.
		s.log.Warn("dispatch: notify failed", "rider_id", riderID, "err", err)
	}
}

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

// DecodeOrderEvent parses a Kafka message from the orders service.
func DecodeOrderEvent(b []byte) (OrderEvent, error) {
	var e OrderEvent
	err := json.Unmarshal(b, &e)
	return e, err
}
