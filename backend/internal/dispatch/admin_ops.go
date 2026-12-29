package dispatch

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"github.com/kaushik199501/food-delivery-app/backend/internal/dispatch/dispatchdb"
)

// Admin operations (#30): the live map and moving a trip to another rider.

// LiveRider is an online rider on the admin map.
type LiveRider struct {
	RiderID     uuid.UUID  `json:"rider_id"`
	Name        string     `json:"name"`
	Vehicle     string     `json:"vehicle"`
	Lat         float64    `json:"lat"`
	Lng         float64    `json:"lng"`
	BusyOrderID *uuid.UUID `json:"busy_order_id,omitempty"`
}

// LiveJob is an open trip on the admin map.
type LiveJob struct {
	OrderID      uuid.UUID  `json:"order_id"`
	Code         string     `json:"code"`
	Status       string     `json:"status"` // searching, assigned
	PickedUp     bool       `json:"picked_up"`
	RiderID      *uuid.UUID `json:"rider_id,omitempty"`
	RestaurantID uuid.UUID  `json:"restaurant_id"`
	PickupLat    float64    `json:"pickup_lat"`
	PickupLng    float64    `json:"pickup_lng"`
	DropLat      float64    `json:"drop_lat"`
	DropLng      float64    `json:"drop_lng"`
	Shared       bool       `json:"shared"` // on one trip with another order
	Round        int        `json:"round"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Live is the whole map: every online rider and every open trip.
type Live struct {
	Riders []LiveRider `json:"riders"`
	Jobs   []LiveJob   `json:"jobs"`
	At     time.Time   `json:"at"`
}

// Online lists riders whose last ping is still fresh, with their position
// and current trip: three Redis round trips whatever the fleet size.
func (f *Fleet) Online(ctx context.Context) ([]LiveRider, error) {
	ids, err := f.rdb.ZRange(ctx, keyGeo, 0, -1).Result()
	if err != nil || len(ids) == 0 {
		return []LiveRider{}, err
	}
	pos, err := f.rdb.GeoPos(ctx, keyGeo, ids...).Result()
	if err != nil {
		return nil, err
	}
	seen := make([]*redis.IntCmd, len(ids))
	busy := make([]*redis.StringCmd, len(ids))
	_, err = f.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for i, id := range ids {
			seen[i] = p.Exists(ctx, "dispatch:rider:"+id+":seen")
			busy[i] = p.Get(ctx, "dispatch:rider:"+id+":busy")
		}
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	out := make([]LiveRider, 0, len(ids))
	for i, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil || pos[i] == nil || seen[i].Val() != 1 {
			continue
		}
		r := LiveRider{RiderID: id, Lat: pos[i].Latitude, Lng: pos[i].Longitude}
		if b, err := uuid.Parse(busy[i].Val()); err == nil {
			r.BusyOrderID = &b
		}
		out = append(out, r)
	}
	return out, nil
}

// LiveMap gathers riders and open trips for the admin map.
func (s *Service) LiveMap(ctx context.Context) (*Live, error) {
	riders, err := s.fleet.Online(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(riders))
	for i, r := range riders {
		ids[i] = r.RiderID
	}
	if len(ids) > 0 {
		names, err := s.q.RiderNames(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID := make(map[uuid.UUID]dispatchdb.RiderNamesRow, len(names))
		for _, n := range names {
			byID[n.RiderID] = n
		}
		for i := range riders {
			riders[i].Name, riders[i].Vehicle = byID[riders[i].RiderID].FullName, byID[riders[i].RiderID].Vehicle
		}
	}
	jobs, err := s.q.OpenJobs(ctx)
	if err != nil {
		return nil, err
	}
	out := &Live{Riders: riders, Jobs: make([]LiveJob, 0, len(jobs)), At: s.now()}
	for _, j := range jobs {
		lj := LiveJob{OrderID: j.OrderID, Code: j.OrderCode, Status: j.Status, PickedUp: j.PickedUpAt != nil, RestaurantID: j.RestaurantID,
			PickupLat: j.PickupLat, PickupLng: j.PickupLng, DropLat: j.DropLat, DropLng: j.DropLng, Shared: j.TripID.Valid, Round: int(j.Round), CreatedAt: j.CreatedAt}
		if j.RiderID.Valid {
			id := j.RiderID.UUID
			lj.RiderID = &id
		}
		out.Jobs = append(out.Jobs, lj)
	}
	return out, nil
}

var errPickedUp = newErr(http.StatusConflict, "picked_up", "the rider already has the food; it can't move to someone else now")

// Reassign takes a trip from its rider before pickup and offers it to other
// riders straight away (the old rider isn't offered it again). Orders
// records who did it in the order's history.
func (s *Service) Reassign(ctx context.Context, orderID uuid.UUID, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 200 {
		return newErr(http.StatusBadRequest, "invalid_request", "say why (up to 200 characters)")
	}
	job, err := s.q.GetJob(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if job.Status != "assigned" || !job.RiderID.Valid {
		return newErr(http.StatusConflict, "not_assigned", "no rider has this order right now")
	}
	if job.PickedUpAt != nil {
		return errPickedUp
	}
	rider := job.RiderID.UUID
	if err := s.orders.Unassign(ctx, orderID, rider, "rider reassigned: "+reason); err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := splitTrip(ctx, q, job); err != nil {
			return err
		}
		if err := q.ReleaseJob(ctx, dispatchdb.ReleaseJobParams{OrderID: orderID, RiderID: nullID(rider)}); err != nil {
			return err
		}
		return q.SetOfferReassigned(ctx, dispatchdb.SetOfferReassignedParams{OrderID: orderID, RiderID: rider})
	})
	if err != nil {
		return err
	}
	if err := s.nextOrder(ctx, rider, orderID); err != nil {
		return err
	}
	s.notify(ctx, rider, orderID, "closed")
	return s.q.ExpediteJob(ctx, orderID)
}
