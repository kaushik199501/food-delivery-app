package catalog

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

// Honest ETAs (#23). A busy kitchen adds minutes for a while instead of going
// offline; a zone delay (rain, high demand, traffic, festival) adds minutes to
// every delivery in the zone. Both show up in the ETA customers see and as a
// banner saying why.

// DelayReasons are the reasons a zone can be slowed for.
var DelayReasons = []string{"rain", "demand", "traffic", "festival"}

// SetZoneDelay slows (minutes > 0) or restores (0) deliveries in a zone.
func (s *Service) SetZoneDelay(ctx context.Context, id uuid.UUID, minutes int, reason string) error {
	if minutes < 0 || minutes > 60 {
		return invalidf("extra minutes must be 0 to 60")
	}
	if minutes == 0 {
		reason = ""
	} else if !slices.Contains(DelayReasons, reason) {
		return invalidf("reason must be rain, demand, traffic or festival")
	}
	n, err := s.q.SetZoneDelay(ctx, catalogdb.SetZoneDelayParams{ID: id, DelayMinutes: int16(minutes), DelayReason: reason})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Busy is a restaurant's busy mode as the dashboard shows it.
type Busy struct {
	ExtraMinutes int        `json:"extra_minutes"`
	Until        *time.Time `json:"until,omitempty"`
}

// SetBusy adds extraMinutes to the restaurant's prep time for the next
// forMinutes (both 0 = back to normal) and drops its cached page.
func (s *Service) SetBusy(ctx context.Context, id uuid.UUID, extraMinutes, forMinutes int) (Busy, error) {
	switch {
	case extraMinutes == 0:
		forMinutes = 0
	case extraMinutes < 5 || extraMinutes > 60:
		return Busy{}, invalidf("extra time must be 5 to 60 minutes")
	case forMinutes < 15 || forMinutes > 240:
		return Busy{}, invalidf("busy mode can last 15 minutes to 4 hours")
	}
	var until pgtype.Timestamptz
	out := Busy{ExtraMinutes: extraMinutes}
	if extraMinutes > 0 {
		t := s.now().Add(time.Duration(forMinutes) * time.Minute).Truncate(time.Second)
		until = pgtype.Timestamptz{Time: t, Valid: true}
		out.Until = &t
	}
	n, err := s.q.SetRestaurantBusy(ctx, catalogdb.SetRestaurantBusyParams{ID: id, ExtraMinutes: int16(extraMinutes), Until: until})
	if err != nil {
		return Busy{}, err
	}
	if n == 0 {
		return Busy{}, ErrNotFound
	}
	return out, s.InvalidateRestaurant(ctx, id)
}
