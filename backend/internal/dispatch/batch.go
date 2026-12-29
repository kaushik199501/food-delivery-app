package dispatch

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

// Two orders on one trip (#49).
//
// A rider on the way to a kitchen may be offered a second order from the same
// place or one close by, but only when both customers still get their food by
// the time they were promised. The first order's pay never changes; the added
// one pays a fixed amount plus the extra distance, shown before the rider
// says yes. If either order falls away, the other pays in full.

const (
	joinPickupM = 800             // kitchens at most this far apart
	perKm       = 4 * time.Minute // city traffic, as in geo.ETAMinutes
	atCounter   = 2 * time.Minute // per kitchen
	atDoor      = 2 * time.Minute // per customer
)

// plan is a trip with two orders, in the order to visit them.
type plan struct {
	PickupSecond bool // the added order is picked up second
	DropSecond   bool // and dropped off second
	ExtraM       int  // longer than the first order's trip alone
	PayPaise     int64
}

// planJoin works out whether order b fits into the trip for a, with the rider
// at pos now, and the shortest way to do it. Food not ready means waiting.
func planJoin(now time.Time, pos geo.Point, a, b dispatchdb.DispatchJob, r Rules) (plan, bool) {
	if !r.Batching || a.PromisedAt == nil || b.PromisedAt == nil {
		return plan{}, false
	}
	pickup := func(j dispatchdb.DispatchJob) geo.Point { return geo.Point{Lat: j.PickupLat, Lng: j.PickupLng} }
	drop := func(j dispatchdb.DispatchJob) geo.Point { return geo.Point{Lat: j.DropLat, Lng: j.DropLng} }
	dist := func(p, q geo.Point) int { return geo.DistanceM(p.Lat, p.Lng, q.Lat, q.Lng) }
	ride := func(m int) time.Duration { return perKm * time.Duration(m) / 1000 }
	if dist(pickup(a), pickup(b)) > joinPickupM {
		return plan{}, false
	}
	var best plan
	found, bestM := false, 0
	for _, pickupSecond := range []bool{true, false} {
		for _, dropSecond := range []bool{true, false} {
			p1, p2, d1, d2 := a, b, a, b
			if !pickupSecond {
				p1, p2 = b, a
			}
			if !dropSecond {
				d1, d2 = b, a
			}
			at, m := now.Add(ride(dist(pos, pickup(p1)))), 0
			wait := func(ready *time.Time) {
				if ready != nil && ready.After(at) {
					at = *ready
				}
				at = at.Add(atCounter)
			}
			leg := func(p, q geo.Point) {
				d := dist(p, q)
				m += d
				at = at.Add(ride(d))
			}
			wait(p1.ReadyBy)
			leg(pickup(p1), pickup(p2))
			// Two bags waiting at the same counter are one stop.
			if p1.RestaurantID != p2.RestaurantID || (p2.ReadyBy != nil && p2.ReadyBy.After(at)) {
				wait(p2.ReadyBy)
			}
			leg(pickup(p2), drop(d1))
			if at.After(*d1.PromisedAt) {
				continue
			}
			at = at.Add(atDoor)
			leg(drop(d1), drop(d2))
			if at.After(*d2.PromisedAt) {
				continue
			}
			if !found || m < bestM {
				found, bestM = true, m
				best = plan{PickupSecond: pickupSecond, DropSecond: dropSecond, ExtraM: max(0, m-int(a.TripM))}
			}
		}
	}
	// A detour as long as a trip of its own helps nobody.
	if !found || best.ExtraM > r.BatchMaxExtraM || best.ExtraM > int(b.TripM)+joinPickupM {
		return plan{}, false
	}
	best.PayPaise = r.AddedPayout(best.ExtraM, b.PayoutPaise-b.ExtraPaise) + b.ExtraPaise
	return best, true
}

type joinCandidate struct {
	Candidate
	plan plan
}

// joins finds the riders who could add this job to the trip they are on.
func (s *Service) joins(ctx context.Context, q *dispatchdb.Queries, job dispatchdb.DispatchJob, skip map[uuid.UUID]bool) ([]joinCandidate, error) {
	rules := s.Rules(ctx)
	if !rules.Batching || job.PromisedAt == nil {
		return nil, nil
	}
	const latDeg, lngDeg = joinPickupM / 111000.0, joinPickupM / 95000.0 // generous at India's latitudes
	near, err := q.JoinableJobs(ctx, dispatchdb.JoinableJobsParams{
		LatMin: job.PickupLat - latDeg, LatMax: job.PickupLat + latDeg, LngMin: job.PickupLng - lngDeg, LngMax: job.PickupLng + lngDeg,
	})
	if err != nil || len(near) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(near))
	for i, j := range near {
		ids[i] = j.RiderID.UUID
	}
	pos, err := s.fleet.Positions(ctx, ids)
	if err != nil {
		return nil, err
	}
	full := map[uuid.UUID]bool{}
	if job.CashPaise > 0 {
		if full, err = s.overCash(ctx, q, ids); err != nil {
			return nil, err
		}
	}
	var out []joinCandidate
	for _, j := range near {
		id := j.RiderID.UUID
		at, online := pos[id]
		if !online || skip[id] || full[id] {
			continue
		}
		if p, ok := planJoin(s.now(), at, j, job, rules); ok {
			out = append(out, joinCandidate{Candidate{RiderID: id, DistM: geo.DistanceM(at.Lat, at.Lng, job.PickupLat, job.PickupLng)}, p})
		}
	}
	return out, nil
}

// rejoin looks again at the other offers a rider had open when they accepted
// a job: those that fit become additions to the trip, the rest are closed.
func (s *Service) rejoin(ctx context.Context, riderID uuid.UUID, trip dispatchdb.DispatchJob) error {
	open, err := s.q.OpenOffersOf(ctx, riderID)
	if err != nil || len(open) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(open))
	for i, o := range open {
		ids[i] = o.OrderID
	}
	jobs, err := s.q.JobsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	pos, err := s.fleet.Positions(ctx, []uuid.UUID{riderID})
	if err != nil {
		return err
	}
	at, online := pos[riderID]
	for _, j := range jobs { // at most a handful: the offers on one phone
		if p, ok := planJoin(s.now(), at, trip, j, s.Rules(ctx)); ok && online {
			err = s.q.MakeBatchOffer(ctx, dispatchdb.MakeBatchOfferParams{
				BatchPaise: pgtype.Int8{Int64: p.PayPaise, Valid: true}, ExtraM: int32(p.ExtraM), OrderID: j.OrderID, RiderID: riderID,
			})
		} else {
			err = s.q.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "lost", OrderID: j.OrderID, RiderID: riderID})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func seq(second bool) int16 {
	if second {
		return 2
	}
	return 1
}

// acceptJoin adds the order to the rider's trip at the pay they were shown,
// if both promises can still be kept.
func (s *Service) acceptJoin(ctx context.Context, riderID, orderID uuid.UUID, pay int64) (*Trip, error) {
	active, err := s.q.ActiveJobs(ctx, nullID(riderID))
	if err != nil {
		return nil, err
	}
	added, err := s.q.GetJob(ctx, orderID)
	if err != nil {
		return nil, err
	}
	pos, err := s.fleet.Positions(ctx, []uuid.UUID{riderID})
	if err != nil {
		return nil, err
	}
	at, online := pos[riderID]
	var p plan
	ok := len(active) == 1 && !active[0].TripID.Valid && active[0].PickedUpAt == nil && online
	if ok {
		p, ok = planJoin(s.now(), at, active[0], added, s.Rules(ctx))
	}
	if !ok {
		if err := s.q.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "lost", OrderID: orderID, RiderID: riderID}); err != nil {
			return nil, err
		}
		return nil, errOfferGone
	}
	first := active[0]
	var job dispatchdb.DispatchJob
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.OpenTrip(ctx, dispatchdb.OpenTripParams{
			PickupSeq: seq(!p.PickupSecond), DropSeq: seq(!p.DropSecond), OrderID: first.OrderID, RiderID: nullID(riderID),
		}); err != nil {
			return err
		}
		var err error
		job, err = q.ClaimForTrip(ctx, dispatchdb.ClaimForTripParams{
			RiderID: nullID(riderID), TripID: nullID(first.OrderID), PickupSeq: seq(p.PickupSecond), DropSeq: seq(p.DropSecond),
			PayoutPaise: pay, OrderID: orderID,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		_ = s.q.SetOfferStatus(ctx, dispatchdb.SetOfferStatusParams{Status: "lost", OrderID: orderID, RiderID: riderID})
		return nil, errOfferGone
	}
	if err != nil {
		return nil, err
	}
	if err := s.orders.Assign(ctx, orderID, riderID); err != nil {
		// Hand the added order back; the first trip goes on as before.
		if rerr := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if err := splitTrip(ctx, q, job); err != nil {
				return err
			}
			return q.ReleaseJob(ctx, dispatchdb.ReleaseJobParams{OrderID: orderID, RiderID: nullID(riderID)})
		}); rerr != nil {
			s.log.Error("dispatch: release after failed assign", "order_id", orderID, "err", rerr)
		}
		return nil, err
	}
	if err := s.settleOffers(ctx, riderID, orderID); err != nil {
		return nil, err
	}
	if err := s.q.CloseRiderOffers(ctx, riderID); err != nil { // two orders is the most
		return nil, err
	}
	t := tripOf(job)
	return &t, nil
}

// splitTrip makes the other order on a job's trip an ordinary trip again.
func splitTrip(ctx context.Context, q *dispatchdb.Queries, job dispatchdb.DispatchJob) error {
	if !job.TripID.Valid {
		return nil
	}
	return q.LeaveTrip(ctx, dispatchdb.LeaveTripParams{TripID: job.TripID, OrderID: job.OrderID})
}

// nextOrder moves the rider on when an order leaves their hands: to the other
// order on the trip, or free for new offers.
func (s *Service) nextOrder(ctx context.Context, riderID, orderID uuid.UUID) error {
	active, err := s.q.ActiveJobs(ctx, nullID(riderID))
	if err != nil {
		return err
	}
	for _, j := range active {
		if j.OrderID != orderID {
			return s.fleet.SetBusy(ctx, riderID, j.OrderID)
		}
	}
	if err := s.q.EndBatchOffers(ctx, riderID); err != nil {
		return err
	}
	return s.fleet.ClearBusy(ctx, riderID, orderID)
}

// Stop is one place to go on a trip.
type Stop struct {
	Kind      string     `json:"kind"` // pickup, drop
	OrderID   uuid.UUID  `json:"order_id"`
	OrderCode string     `json:"order_code"`
	Lat       float64    `json:"lat"`
	Lng       float64    `json:"lng"`
	Done      bool       `json:"done"`
	By        *time.Time `json:"by,omitempty"` // food ready by, or promised by
}

// CurrentTrip is what the rider is doing now.
type CurrentTrip struct {
	Stops       []Stop `json:"stops"`
	PayoutPaise int64  `json:"payout_paise"`
}

// CurrentTrip lists the stops of the trip in hand: pickups first, then drops.
// A delivered order leaves the list.
func (s *Service) CurrentTrip(ctx context.Context, riderID uuid.UUID) (*CurrentTrip, error) {
	jobs, err := s.q.ActiveJobs(ctx, nullID(riderID))
	if err != nil {
		return nil, err
	}
	out := &CurrentTrip{Stops: []Stop{}}
	pickups := make([]Stop, len(jobs))
	for i, j := range jobs {
		at := i
		if len(jobs) == 2 && jobs[0].PickupSeq > jobs[1].PickupSeq {
			at = 1 - i
		}
		pickups[at] = Stop{Kind: "pickup", OrderID: j.OrderID, OrderCode: j.OrderCode, Lat: j.PickupLat, Lng: j.PickupLng, Done: j.PickedUpAt != nil, By: j.ReadyBy}
		out.PayoutPaise += j.PayoutPaise
	}
	out.Stops = append(out.Stops, pickups...)
	for _, j := range jobs {
		out.Stops = append(out.Stops, Stop{Kind: "drop", OrderID: j.OrderID, OrderCode: j.OrderCode, Lat: j.DropLat, Lng: j.DropLng, By: j.PromisedAt})
	}
	return out, nil
}

// Positions reads where these riders are, leaving out anyone offline: one
// Redis round trip.
func (f *Fleet) Positions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]geo.Point, error) {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = id.String()
	}
	seen := make([]*redis.IntCmd, len(ids))
	var pos *redis.GeoPosCmd
	if _, err := f.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		pos = p.GeoPos(ctx, keyGeo, names...)
		for i, id := range ids {
			seen[i] = p.Exists(ctx, keySeen(id))
		}
		return nil
	}); err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	out := make(map[uuid.UUID]geo.Point, len(ids))
	for i, g := range pos.Val() {
		if g != nil && seen[i].Val() == 1 {
			out[ids[i]] = geo.Point{Lat: g.Latitude, Lng: g.Longitude}
		}
	}
	return out, nil
}
