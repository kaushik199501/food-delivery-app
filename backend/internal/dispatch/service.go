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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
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
	Fields  map[string]string // per-field problems, for forms
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newErr(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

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
	Undeliverable(ctx context.Context, orderID, riderID uuid.UUID) error
	Unassign(ctx context.Context, orderID, riderID uuid.UUID, note string) error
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
	riders *settings.Store[RiderRules]
	levels *settings.Store[LevelRules]
	kyc    *seal.Box        // encrypts rider documents; nil until SetKYC
	blobs  blob.Store       // private store for KYC and doorstep photos
	people people.Directory // identity, to block riders (#53)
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
	riders := settings.New("rider_rules", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, dispatchdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}, DefaultRiderRules, 30*time.Second, log)
	levels := settings.New("rider_levels", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, dispatchdb.PutSettingParams{Key: key, Value: value, UpdatedBy: by})
		},
	}, DefaultLevelRules, 30*time.Second, log)
	return &Service{pool: pool, q: q, fleet: fleet, orders: orders, pub: pub, rules: rules, tuning: tuning, riders: riders, levels: levels, log: log, now: time.Now}
}

// SetKYC gives the service the key for rider documents and the private
// store for document and doorstep photos.
func (s *Service) SetKYC(box *seal.Box, store blob.Store) { s.kyc, s.blobs = box, store }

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
	TotalPaise    int64      `json:"total_paise"`
	TipPaise      int64      `json:"tip_paise"`
	PaymentMethod string     `json:"payment_method"`
	// "pickup" orders (#36) need no rider.
	Fulfilment string `json:"fulfilment"`
	// Both from #49 on; a job without them never shares a trip.
	ReadyBy  *time.Time `json:"ready_by"`
	ArriveBy *time.Time `json:"arrive_by"`
	// For extra pay in rain or a rush (#50).
	ZoneID        *uuid.UUID `json:"zone_id"`
	SurgeFeePaise int64      `json:"surge_fee_paise"`
	SurgeReason   string     `json:"surge_reason"`
}

// HandleOrderEvent reacts to an order change. Safe to call more than once
// with the same event.
func (s *Service) HandleOrderEvent(ctx context.Context, e OrderEvent) error {
	switch e.Status {
	case "accepted", "ready":
		if e.Status == "ready" {
			if err := s.q.SetReady(ctx, e.OrderID); err != nil {
				return err
			}
		}
		if e.RiderID != nil || e.Fulfilment == "pickup" || e.Fulfilment == "restaurant" {
			return nil
		}
		return s.open(ctx, e)
	case "picked_up":
		return s.q.SetPickedUp(ctx, e.OrderID)
	case "delivered":
		return s.finish(ctx, e.OrderID, "delivered")
	case "cancelled", "rejected":
		return s.finish(ctx, e.OrderID, "cancelled")
	}
	return nil
}

func (s *Service) open(ctx context.Context, e OrderEvent) error {
	trip := geo.DistanceM(e.RestaurantLat, e.RestaurantLng, e.DeliveryLat, e.DeliveryLng)
	var cash int64
	if e.PaymentMethod == "cod" {
		cash = e.TotalPaise
	}
	extra, why, err := s.extraFor(ctx, e)
	if err != nil {
		return err
	}
	job, err := s.q.CreateJob(ctx, dispatchdb.CreateJobParams{
		OrderID: e.OrderID, OrderCode: e.Code, CustomerID: e.CustomerID, RestaurantID: e.RestaurantID,
		PickupLat: e.RestaurantLat, PickupLng: e.RestaurantLng, DropLat: e.DeliveryLat, DropLng: e.DeliveryLng,
		TripM: int32(trip), PayoutPaise: s.Rules(ctx).Payout(trip) + extra, CashPaise: cash, TipPaise: e.TipPaise,
		PromisedAt: e.ArriveBy, ReadyBy: e.ReadyBy, ZoneID: nullZone(e.ZoneID), ExtraPaise: extra, ExtraReason: why,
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
		if outcome == "cancelled" {
			// The rider waited, called and took a photo: the trip still pays.
			if u, err := qtx.GetUnreachable(ctx, orderID); err == nil && u.ClosedAt != nil {
				outcome = "undeliverable"
			} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var err error
		job, err = qtx.FinishJob(ctx, dispatchdb.FinishJobParams{Status: outcome, OrderID: orderID})
		if err != nil {
			return err
		}
		if job.Status == "delivered" && job.RiderID.Valid {
			if err := s.afterDelivery(ctx, qtx, job); err != nil {
				return err
			}
		}
		if job.Status == "cancelled" {
			if err := splitTrip(ctx, qtx, job); err != nil {
				return err
			}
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
		if err := s.nextOrder(ctx, job.RiderID.UUID, orderID); err != nil {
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
	cands, err := s.nearby(ctx, q, job, rules.Radius(next), rules.RidersPerRound, skip)
	if err != nil {
		return err
	}
	if len(cands) == 0 && len(offered) > 0 {
		// Everyone nearby has seen it once. Offer it again to the riders
		// who let it expire or declined, in case they're free now; never to
		// a rider ops took it from (#30).
		taken, err := q.ReassignedRiders(ctx, job.OrderID)
		if err != nil {
			return err
		}
		never := make(map[uuid.UUID]bool, len(taken))
		for _, r := range taken {
			never[r] = true
		}
		cands, err = s.nearby(ctx, q, job, rules.Radius(next), rules.RidersPerRound, never)
		if err != nil {
			return err
		}
	}
	// Riders already heading to a kitchen near by can add this one to their trip.
	joins, err := s.joins(ctx, q, job, skip)
	if err != nil {
		return err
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
	for _, c := range joins {
		if err := q.ReOffer(ctx, dispatchdb.ReOfferParams{
			OrderID: job.OrderID, RiderID: c.RiderID, Round: int32(next), PickupM: int32(c.DistM), ExpiresAt: expires,
			BatchPaise: pgtype.Int8{Int64: c.plan.PayPaise, Valid: true}, ExtraM: int32(c.plan.ExtraM),
		}); err != nil {
			return err
		}
		cands = append(cands, c.Candidate)
	}
	if len(cands) == 0 {
		s.log.Warn("dispatch: no riders nearby", "order_id", job.OrderID, "round", next, "radius_m", rules.Radius(next))
	}
	for _, c := range cands {
		s.notify(ctx, c.RiderID, job.OrderID, "offered")
	}
	return nil
}

// nearby finds free riders for a job. A cash-on-delivery job skips riders
// already holding the cash limit (one query for the whole batch).
func (s *Service) nearby(ctx context.Context, q *dispatchdb.Queries, job dispatchdb.DispatchJob, radiusM, limit int, skip map[uuid.UUID]bool) ([]Candidate, error) {
	if job.CashPaise == 0 {
		return s.fleet.Nearby(ctx, job.PickupLat, job.PickupLng, radiusM, limit, skip)
	}
	cands, err := s.fleet.Nearby(ctx, job.PickupLat, job.PickupLng, radiusM, limit*3, skip)
	if err != nil || len(cands) == 0 {
		return cands, err
	}
	ids := make([]uuid.UUID, len(cands))
	for i, c := range cands {
		ids[i] = c.RiderID
	}
	full, err := s.overCash(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := cands[:0]
	for _, c := range cands {
		if !full[c.RiderID] && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

// overCash returns which of these riders hold the cash limit already.
func (s *Service) overCash(ctx context.Context, q *dispatchdb.Queries, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	over, err := q.RidersOverCash(ctx, dispatchdb.RidersOverCashParams{RiderIds: ids, LimitPaise: s.RiderRules(ctx).CashLimitPaise})
	if err != nil {
		return nil, err
	}
	full := make(map[uuid.UUID]bool, len(over))
	for _, id := range over {
		full[id] = true
	}
	return full, nil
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
	return s.Report(ctx, riderID, lat, lng, false)
}

// Report is GoOnline with what the phone said about the fix: mocked means it
// came from a fake GPS app (#53).
func (s *Service) Report(ctx context.Context, riderID uuid.UUID, lat, lng float64, mocked bool) (*RiderHome, error) {
	if !geo.Valid(lat, lng) {
		return nil, errBadLocation
	}
	if err := s.checkFix(ctx, riderID, lat, lng, mocked); err != nil {
		return nil, err
	}
	// Checked when the rider switches on, not on every 15-second ping.
	if st, err := s.fleet.State(ctx, riderID); err != nil {
		return nil, err
	} else if !st.Online {
		if err := s.readyToWork(ctx, riderID); err != nil {
			return nil, err
		}
	}
	if err := s.fleet.Ping(ctx, riderID, lat, lng); err != nil {
		return nil, err
	}
	at := s.now()
	if err := s.q.CountAttendance(ctx, dispatchdb.CountAttendanceParams{
		RiderID: riderID, Now: at, HereAfter: at.Add(-90 * time.Second), CountBefore: at.Add(-30 * time.Second),
	}); err != nil {
		return nil, err
	}
	home, err := s.Home(ctx, riderID)
	if err != nil {
		return nil, err
	}
	if home.BusyOrderID != nil && s.pub != nil {
		// Everyone whose food is on this trip follows the rider.
		jobs, err := s.q.ActiveJobs(ctx, nullID(riderID))
		if err != nil {
			return nil, err
		}
		for _, j := range jobs {
			msg := map[string]any{"order_id": j.OrderID, "lat": lat, "lng": lng, "at": s.now()}
			if err := s.pub.Publish(ctx, TopicRiderLocation, j.OrderID.String(), msg); err != nil {
				s.log.Warn("dispatch: location publish failed", "rider_id", riderID, "err", err)
			}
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
	TodayTipsPaise   int64 `json:"today_tips_paise"`
	TodayBonusPaise  int64 `json:"today_bonus_paise"`
	// Added in #24.
	KYCStatus      string     `json:"kyc_status"` // none, verified, failed
	ZoneID         *uuid.UUID `json:"zone_id,omitempty"`
	CashPaise      int64      `json:"cash_paise"`       // cash held from cash-on-delivery orders
	CashLimitPaise int64      `json:"cash_limit_paise"` // above it, no cash orders until a deposit
	// Added in #50: extra pay that is on in the rider's zone, and the booked
	// shift running now or starting within a day.
	Boost     *Boost `json:"boost,omitempty"`
	NextShift *Shift `json:"next_shift,omitempty"`
	Level     string `json:"level"` // bronze, silver, gold (#51)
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
	h := &RiderHome{RiderState: st, TodayTrips: e.Trips, TodayPayoutPaise: e.PayoutPaise, TodayTipsPaise: e.TipPaise,
		KYCStatus: "none", Level: LevelBronze, CashLimitPaise: s.RiderRules(ctx).CashLimitPaise}
	awards, err := s.q.AwardsOn(ctx, dispatchdb.AwardsOnParams{RiderID: riderID, Day: day(midnight)})
	if err != nil {
		return nil, err
	}
	for _, a := range awards {
		h.TodayBonusPaise += a.BonusPaise
	}
	shiftBonus, err := s.q.ShiftBonusBetween(ctx, dispatchdb.ShiftBonusBetweenParams{RiderID: riderID, Since: &midnight})
	if err != nil {
		return nil, err
	}
	h.TodayBonusPaise += shiftBonus
	r, err := s.q.GetRider(ctx, riderID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if h.Boost, err = s.boostFor(ctx, r.ZoneID); err != nil {
		return nil, err
	}
	next, err := s.q.NextShift(ctx, dispatchdb.NextShiftParams{RiderID: riderID, Now: n, Until: n.Add(24 * time.Hour)})
	if err == nil {
		h.NextShift = &Shift{ID: next.ID, ZoneID: zonePtr(next.ZoneID), StartsAt: next.StartsAt, EndsAt: next.EndsAt, BonusPaise: next.BonusPaise,
			Status: "booked", OnlineMinutes: int(next.OnlineSeconds / 60)}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if r.RiderID == riderID {
		h.KYCStatus, h.CashPaise, h.Level = r.KycStatus, r.CashPaise, r.Level
		if r.ZoneID.Valid {
			h.ZoneID = &r.ZoneID.UUID
		}
	}
	return h, nil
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
	// Added: joins the trip in hand. PayoutPaise is then on top of what that
	// trip pays, and ExtraM is how much longer the trip gets.
	Added  bool  `json:"added"`
	ExtraM int32 `json:"extra_m,omitempty"`
	// Extra pay inside PayoutPaise (#50): rain, demand, late_night, festival.
	ExtraPaise  int64  `json:"extra_paise,omitempty"`
	ExtraReason string `json:"extra_reason,omitempty"`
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
			ExpiresAt: r.ExpiresAt, Added: r.Added, ExtraM: r.ExtraM, ExtraPaise: r.ExtraPaise, ExtraReason: r.ExtraReason,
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
	TipPaise    int64      `json:"tip_paise"`             // the customer's tip, all of it the rider's
	CashPaise   int64      `json:"cash_paise"`            // collected at the door (cash on delivery)
	ExtraPaise  int64      `json:"extra_paise,omitempty"` // rain or rush pay, inside PayoutPaise
	Shared      bool       `json:"shared"`                // delivered on one trip with another order
}

func tripOf(j dispatchdb.DispatchJob) Trip {
	t := Trip{OrderID: j.OrderID, OrderCode: j.OrderCode, Status: j.Status, TripM: j.TripM, PayoutPaise: j.PayoutPaise,
		AssignedAt: j.AssignedAt, FinishedAt: j.FinishedAt, ExtraPaise: j.ExtraPaise, Shared: j.TripID.Valid}
	if j.Status != "undeliverable" {
		t.TipPaise, t.CashPaise = j.TipPaise, j.CashPaise
	}
	return t
}

// Accept gives the order to the rider if nobody beat them to it.
func (s *Service) Accept(ctx context.Context, riderID, orderID uuid.UUID) (*Trip, error) {
	offer, err := s.q.GetOpenOffer(ctx, dispatchdb.GetOpenOfferParams{OrderID: orderID, RiderID: riderID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errOfferGone
		}
		return nil, err
	}
	if offer.BatchPaise.Valid {
		return s.acceptJoin(ctx, riderID, orderID, offer.BatchPaise.Int64)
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
	if err := s.settleOffers(ctx, riderID, orderID); err != nil {
		return nil, err
	}
	if err := s.fleet.SetBusy(ctx, riderID, orderID); err != nil {
		return nil, err
	}
	// Other orders this rider was looking at: add them to the trip or let go.
	if err := s.rejoin(ctx, riderID, job); err != nil {
		s.log.Error("dispatch: offers after accept", "rider_id", riderID, "err", err)
	}
	t := tripOf(job)
	return &t, nil
}

// settleOffers closes the round: this rider has the order, the others lost it.
func (s *Service) settleOffers(ctx context.Context, riderID, orderID uuid.UUID) error {
	var others []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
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
		return err
	}
	for _, r := range others {
		if r != riderID {
			s.notify(ctx, r, orderID, "taken")
		}
	}
	return nil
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
	// OtherStopFirst: the rider drops another order off before this one.
	OtherStopFirst bool `json:"other_stop_first,omitempty"`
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
	p := &RiderPosition{OrderID: orderID, RiderID: &rid, Lat: &lat, Lng: &lng}
	if job.TripID.Valid && job.DropSeq > 1 {
		jobs, err := s.q.ActiveJobs(ctx, job.RiderID)
		if err != nil {
			return nil, err
		}
		p.OtherStopFirst = len(jobs) > 0 && jobs[0].OrderID != orderID
	}
	return p, nil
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
