package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Fleet keeps live rider state in Redis:
//
//	dispatch:riders:geo           GEO set of riders who went online (member = rider id)
//	dispatch:rider:{id}:seen      set on every location ping, expires after SeenTTL
//	dispatch:rider:{id}:busy      order id of the rider's current trip
//
// A rider counts as online while the seen key lives, so a phone that dies or
// loses signal drops out of dispatch on its own after SeenTTL.
type Fleet struct {
	rdb     *redis.Client
	seenTTL time.Duration
}

const keyGeo = "dispatch:riders:geo"

// busyTTL bounds a stuck busy flag if a delivered/cancelled event is lost.
const busyTTL = 6 * time.Hour

func keySeen(id uuid.UUID) string { return "dispatch:rider:" + id.String() + ":seen" }
func keyBusy(id uuid.UUID) string { return "dispatch:rider:" + id.String() + ":busy" }

// NewFleet wraps a Redis client. seenTTL is how long a rider stays online
// after their last location ping.
func NewFleet(rdb *redis.Client, seenTTL time.Duration) *Fleet {
	return &Fleet{rdb: rdb, seenTTL: seenTTL}
}

// Ping records the rider's position and marks them online.
func (f *Fleet) Ping(ctx context.Context, id uuid.UUID, lat, lng float64) error {
	_, err := f.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.GeoAdd(ctx, keyGeo, &redis.GeoLocation{Name: id.String(), Latitude: lat, Longitude: lng})
		p.Set(ctx, keySeen(id), "1", f.seenTTL)
		return nil
	})
	return err
}

// Fix is a position and when it was reported.
type Fix struct {
	Lat, Lng float64
	At       time.Time
}

func keyFix(id uuid.UUID) string { return "dispatch:rider:" + id.String() + ":fix" }

// SwapFix saves the rider's position and returns the one before, if it was
// reported in the last 10 minutes.
func (f *Fleet) SwapFix(ctx context.Context, id uuid.UUID, now Fix) (*Fix, error) {
	b, _ := json.Marshal(now)
	old, err := f.rdb.SetArgs(ctx, keyFix(id), b, redis.SetArgs{TTL: 10 * time.Minute, Get: true}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var was Fix
	if err := json.Unmarshal([]byte(old), &was); err != nil {
		return nil, nil // written by another version
	}
	return &was, nil
}

// Offline removes the rider from dispatch at once.
func (f *Fleet) Offline(ctx context.Context, id uuid.UUID) error {
	_, err := f.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.ZRem(ctx, keyGeo, id.String())
		p.Del(ctx, keySeen(id))
		return nil
	})
	return err
}

// RiderState is what the rider app shows on its home screen.
type RiderState struct {
	Online      bool       `json:"online"`
	BusyOrderID *uuid.UUID `json:"busy_order_id,omitempty"`
}

// State reads one rider's online and busy flags in a single round trip.
func (f *Fleet) State(ctx context.Context, id uuid.UUID) (RiderState, error) {
	var seen *redis.IntCmd
	var busy *redis.StringCmd
	_, err := f.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		seen = p.Exists(ctx, keySeen(id))
		busy = p.Get(ctx, keyBusy(id))
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return RiderState{}, err
	}
	st := RiderState{Online: seen.Val() == 1}
	if b, err := uuid.Parse(busy.Val()); err == nil {
		st.BusyOrderID = &b
	}
	return st, nil
}

// Position is the rider's last reported location.
func (f *Fleet) Position(ctx context.Context, id uuid.UUID) (lat, lng float64, ok bool, err error) {
	pos, err := f.rdb.GeoPos(ctx, keyGeo, id.String()).Result()
	if err != nil || len(pos) == 0 || pos[0] == nil {
		return 0, 0, false, err
	}
	return pos[0].Latitude, pos[0].Longitude, true, nil
}

// SetBusy marks the rider as on a trip so they get no new offers.
func (f *Fleet) SetBusy(ctx context.Context, id, orderID uuid.UUID) error {
	return f.rdb.Set(ctx, keyBusy(id), orderID.String(), busyTTL).Err()
}

// ClearBusy frees the rider for new offers. Only clears the flag if it still
// points at orderID, so a late event for an old trip can't free a rider who
// is already on the next one.
func (f *Fleet) ClearBusy(ctx context.Context, id, orderID uuid.UUID) error {
	cur, err := f.rdb.Get(ctx, keyBusy(id)).Result()
	if errors.Is(err, redis.Nil) {
		return nil
	}
	if err != nil {
		return err
	}
	if cur != orderID.String() {
		return nil
	}
	return f.rdb.Del(ctx, keyBusy(id)).Err()
}

// Candidate is a free online rider near a pickup point.
type Candidate struct {
	RiderID uuid.UUID
	DistM   int
}

// Nearby returns up to limit free, online riders within radiusM of the point,
// nearest first, leaving out the riders in skip. Riders whose seen key has
// expired are removed from the GEO set as they're found.
func (f *Fleet) Nearby(ctx context.Context, lat, lng float64, radiusM, limit int, skip map[uuid.UUID]bool) ([]Candidate, error) {
	// Over-fetch so riders that are busy, stale or skipped don't starve the round.
	locs, err := f.rdb.GeoSearchLocation(ctx, keyGeo, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{
			Longitude: lng, Latitude: lat, Radius: float64(radiusM), RadiusUnit: "m",
			Sort: "ASC", Count: limit*4 + len(skip),
		},
		WithDist: true,
	}).Result()
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(locs))
	dists := make([]float64, 0, len(locs))
	for _, l := range locs {
		id, err := uuid.Parse(l.Name)
		if err != nil || skip[id] {
			continue
		}
		ids = append(ids, id)
		dists = append(dists, l.Dist)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// One round trip for every candidate's flags (no N+1 against Redis).
	seen := make([]*redis.IntCmd, len(ids))
	busy := make([]*redis.IntCmd, len(ids))
	if _, err := f.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for i, id := range ids {
			seen[i] = p.Exists(ctx, keySeen(id))
			busy[i] = p.Exists(ctx, keyBusy(id))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var out []Candidate
	var stale []any
	for i, id := range ids {
		switch {
		case seen[i].Val() == 0:
			stale = append(stale, id.String())
		case busy[i].Val() == 1:
		case len(out) < limit:
			out = append(out, Candidate{RiderID: id, DistM: int(dists[i] + 0.5)})
		}
	}
	if len(stale) > 0 {
		_ = f.rdb.ZRem(ctx, keyGeo, stale...).Err()
	}
	return out, nil
}

// States reads the online and busy flags of many riders in one round trip.
func (f *Fleet) States(ctx context.Context, ids []uuid.UUID) ([]RiderState, error) {
	out := make([]RiderState, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	seen := make([]*redis.IntCmd, len(ids))
	busy := make([]*redis.StringCmd, len(ids))
	_, err := f.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for i, id := range ids {
			seen[i] = p.Exists(ctx, keySeen(id))
			busy[i] = p.Get(ctx, keyBusy(id))
		}
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	for i := range ids {
		out[i].Online = seen[i].Val() == 1
		if b, err := uuid.Parse(busy[i].Val()); err == nil {
			out[i].BusyOrderID = &b
		}
	}
	return out, nil
}
