package catalog

// Where we deliver and when restaurants are open (#17).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
)

var (
	ErrInvalid  = errors.New("catalog: invalid")
	ErrConflict = errors.New("catalog: conflict")
)

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Zone statuses for a customer's point.
const (
	ZoneOK      = "ok"      // inside an active zone, or zones aren't set up
	ZoneOutside = "outside" // zones exist and the point is in none of them
	ZonePaused  = "paused"  // inside a zone that is paused right now
)

// ZoneInfo tells the app whether we deliver to a point.
type ZoneInfo struct {
	Status string     `json:"status"`
	ID     *uuid.UUID `json:"id,omitempty"`
	Name   string     `json:"name,omitempty"`
	Reason string     `json:"reason,omitempty"` // why a zone is paused, shown to customers
	// DelayMinutes are added to every ETA in the zone (rain, high demand…).
	DelayMinutes int    `json:"delay_minutes"`
	DelayReason  string `json:"delay_reason,omitempty"`
	// ExtraFeePaise is an incident fee on every order in the zone (#30).
	ExtraFeePaise int64 `json:"extra_fee_paise,omitempty"`
}

// Deliverable reports whether orders can go to this point.
func (z ZoneInfo) Deliverable() bool { return z.Status == ZoneOK }

// zoning caches "are any zones set up?" for 30 s: it changes once in a blue moon
// and every restaurant list asks.
type zoning struct {
	mu    sync.Mutex
	at    time.Time
	count int64
}

func (s *Service) zonesOn(ctx context.Context) (bool, error) {
	s.zoning.mu.Lock()
	defer s.zoning.mu.Unlock()
	if time.Since(s.zoning.at) < 30*time.Second {
		return s.zoning.count > 0, nil
	}
	n, err := s.q.CountZones(ctx)
	if err != nil {
		return false, err
	}
	s.zoning.at, s.zoning.count = time.Now(), n
	return n > 0, nil
}

func (s *Service) forgetZoning() {
	s.zoning.mu.Lock()
	s.zoning.at = time.Time{}
	s.zoning.mu.Unlock()
}

// ZoneAt says whether we deliver to a point.
func (s *Service) ZoneAt(ctx context.Context, lat, lng float64) (ZoneInfo, error) {
	on, err := s.zonesOn(ctx)
	if err != nil || !on {
		return ZoneInfo{Status: ZoneOK}, err
	}
	z, err := s.q.ZoneAt(ctx, catalogdb.ZoneAtParams{Lat: lat, Lng: lng})
	if errors.Is(err, pgx.ErrNoRows) {
		return ZoneInfo{Status: ZoneOutside}, nil
	}
	if err != nil {
		return ZoneInfo{}, err
	}
	info := ZoneInfo{Status: ZoneOK, ID: &z.ID, Name: z.Name, DelayMinutes: int(z.DelayMinutes), DelayReason: z.DelayReason, ExtraFeePaise: int64(z.ExtraFeePaise)}
	if z.IsPaused {
		info.Status, info.Reason = ZonePaused, z.PauseReason
	}
	return info, nil
}

// Serviceability is everything that decides whether a restaurant can deliver
// to a point now. The order service turns it into a clear message.
type Serviceability struct {
	OpenState
	Zone ZoneInfo `json:"zone"`
	// SameZone is false when the restaurant is outside the customer's zone.
	SameZone bool `json:"same_zone"`
}

func (s *Service) serviceability(ctx context.Context, restaurantID uuid.UUID, lat, lng float64, now time.Time) (Serviceability, error) {
	hours, err := s.q.ListHours(ctx, []uuid.UUID{restaurantID})
	if err != nil {
		return Serviceability{}, err
	}
	out := Serviceability{OpenState: OpenAt(slotsFromRows(hours)[restaurantID], now), SameZone: true}
	if out.Zone, err = s.ZoneAt(ctx, lat, lng); err != nil {
		return out, err
	}
	if out.Zone.ID != nil {
		out.SameZone, err = s.q.RestaurantInZone(ctx, catalogdb.RestaurantInZoneParams{RestaurantID: restaurantID, ZoneID: *out.Zone.ID})
	}
	return out, err
}

// NearbyRestaurant is a list row with whether it's open and how long delivery takes.
type NearbyRestaurant struct {
	catalogdb.ListNearbyRestaurantsRow
	OpenState
	EtaMinutes int `json:"eta_minutes"`
}

// NearbyResult is the home list plus whether we deliver to the point at all.
type NearbyResult struct {
	Restaurants []NearbyRestaurant `json:"restaurants"`
	// Total matching before the limit, for "24 restaurants" headers.
	Total int      `json:"total"`
	Zone  ZoneInfo `json:"zone"`
}

// ---------- Hours ----------

// Hours returns a restaurant's week of opening hours (empty: open all day).
func (s *Service) Hours(ctx context.Context, id uuid.UUID) ([]Slot, error) {
	if _, err := s.q.GetRestaurant(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := s.q.ListHours(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	out := slotsFromRows(rows)[id]
	if out == nil {
		out = []Slot{}
	}
	return out, nil
}

// SetHours replaces a restaurant's opening hours. An empty week means open all day.
func (s *Service) SetHours(ctx context.Context, id uuid.UUID, slots []Slot) error {
	if len(slots) > 7*maxSlotsPerDay {
		return invalidf("too many opening periods")
	}
	if err := ValidateSlots(slots); err != nil {
		return invalidf("%s", err.Error())
	}
	if _, err := s.q.GetRestaurant(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	p := catalogdb.ReplaceHoursParams{RestaurantID: id}
	for _, sl := range slots {
		p.Days = append(p.Days, int16(sl.Day))
		p.Opens = append(p.Opens, pgTime(sl.Opens))
		p.Closes = append(p.Closes, pgTime(sl.Closes))
	}
	if err := s.q.ReplaceHours(ctx, p); err != nil {
		return err
	}
	return s.InvalidateRestaurant(ctx, id)
}

// ---------- Zones (admin) ----------

// Zone is a delivery area. Polygon is a closed ring of [lng, lat] points.
type Zone struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	IsPaused     bool      `json:"is_paused"`
	PauseReason  string    `json:"pause_reason"`
	DelayMinutes int       `json:"delay_minutes"`
	DelayReason  string    `json:"delay_reason"`
	// ExtraFeePaise is the incident fee on every order in the zone (#30).
	ExtraFeePaise int64        `json:"extra_fee_paise"`
	Polygon       [][2]float64 `json:"polygon"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// ZoneInput creates or reshapes a zone. Polygon needs at least 3 distinct points;
// it is closed for you.
type ZoneInput struct {
	Name    string       `json:"name"`
	Polygon [][2]float64 `json:"polygon"`
}

func (in *ZoneInput) geojson() (string, error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(in.Name)); n < 2 || n > 60 {
		return "", invalidf("zone name must be 2 to 60 characters")
	}
	ring := append([][2]float64(nil), in.Polygon...)
	if len(ring) > 1 && ring[0] == ring[len(ring)-1] {
		ring = ring[:len(ring)-1]
	}
	if len(ring) < 3 || len(ring) > 200 {
		return "", invalidf("draw at least 3 points (up to 200)")
	}
	for _, p := range ring {
		if !geo.Valid(p[1], p[0]) {
			return "", invalidf("every point must be a real [lng, lat]")
		}
	}
	ring = append(ring, ring[0])
	b, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}})
	return string(b), nil
}

func (s *Service) Zones(ctx context.Context) ([]Zone, error) {
	rows, err := s.q.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(rows))
	for _, r := range rows {
		var g struct {
			Coordinates [][][2]float64 `json:"coordinates"`
		}
		_ = json.Unmarshal([]byte(r.Geojson), &g)
		z := Zone{ID: r.ID, Name: r.Name, IsPaused: r.IsPaused, PauseReason: r.PauseReason,
			DelayMinutes: int(r.DelayMinutes), DelayReason: r.DelayReason, ExtraFeePaise: int64(r.ExtraFeePaise), UpdatedAt: r.UpdatedAt.Time}
		if len(g.Coordinates) > 0 {
			z.Polygon = g.Coordinates[0]
		}
		out = append(out, z)
	}
	return out, nil
}

// shape builds and checks a zone's GeoJSON; crossing lines are refused.
func (s *Service) shape(ctx context.Context, in *ZoneInput) (string, error) {
	gj, err := in.geojson()
	if err != nil {
		return "", err
	}
	ok, err := s.q.ValidShape(ctx, gj)
	if err != nil {
		return "", zoneErr(err)
	}
	if !ok {
		return "", invalidf("the shape's edges cross each other; redraw it")
	}
	return gj, nil
}

func (s *Service) CreateZone(ctx context.Context, in ZoneInput) (uuid.UUID, error) {
	gj, err := s.shape(ctx, &in)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := s.q.CreateZone(ctx, catalogdb.CreateZoneParams{Name: in.Name, Geojson: gj})
	if err != nil {
		return uuid.Nil, zoneErr(err)
	}
	s.forgetZoning()
	return id, nil
}

func (s *Service) UpdateZone(ctx context.Context, id uuid.UUID, in ZoneInput) error {
	gj, err := s.shape(ctx, &in)
	if err != nil {
		return err
	}
	n, err := s.q.UpdateZone(ctx, catalogdb.UpdateZoneParams{ID: id, Name: in.Name, Geojson: gj})
	if err != nil {
		return zoneErr(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// PauseZone stops (or restarts) orders to a zone, with a reason customers see.
func (s *Service) PauseZone(ctx context.Context, id uuid.UUID, paused bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if !paused {
		reason = ""
	} else if reason == "" {
		return invalidf("say why, e.g. Heavy rain")
	}
	if len([]rune(reason)) > 120 {
		return invalidf("reason can be up to 120 characters")
	}
	n, err := s.q.PauseZone(ctx, catalogdb.PauseZoneParams{ID: id, IsPaused: paused, PauseReason: reason})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Incident is the switch ops flips when a zone has trouble (#30): heavy rain,
// a strike, a festival rush. Any mix of: stop taking orders, add minutes to
// every ETA, add a fee to every order (shown as a surge fee with its reason).
type Incident struct {
	Paused        bool   `json:"paused"`
	PauseReason   string `json:"pause_reason"`
	DelayMinutes  int    `json:"delay_minutes"`
	DelayReason   string `json:"delay_reason"` // rain, demand, traffic, festival
	ExtraFeePaise int64  `json:"extra_fee_paise"`
}

// SetIncident sets a zone's incident switch in one change; all zeros ends it.
func (s *Service) SetIncident(ctx context.Context, id uuid.UUID, in Incident) error {
	in.PauseReason = strings.TrimSpace(in.PauseReason)
	switch {
	case in.Paused && in.PauseReason == "":
		return invalidf("say why the zone is paused, e.g. Heavy rain")
	case len([]rune(in.PauseReason)) > 120:
		return invalidf("reason can be up to 120 characters")
	case in.DelayMinutes < 0 || in.DelayMinutes > 60:
		return invalidf("extra minutes must be 0 to 60")
	case in.ExtraFeePaise < 0 || in.ExtraFeePaise > 10000:
		return invalidf("extra fee must be ₹0 to ₹100")
	case (in.DelayMinutes > 0 || in.ExtraFeePaise > 0) && !slices.Contains(DelayReasons, in.DelayReason):
		return invalidf("reason must be rain, demand, traffic or festival")
	}
	if !in.Paused {
		in.PauseReason = ""
	}
	if in.DelayMinutes == 0 && in.ExtraFeePaise == 0 {
		in.DelayReason = ""
	}
	n, err := s.q.SetZoneIncident(ctx, catalogdb.SetZoneIncidentParams{
		ID: id, IsPaused: in.Paused, PauseReason: in.PauseReason, DelayMinutes: int16(in.DelayMinutes),
		DelayReason: in.DelayReason, ExtraFeePaise: int32(in.ExtraFeePaise),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) DeleteZone(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.DeleteZone(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.forgetZoning()
	return nil
}

func zoneErr(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "zones_name_key"):
		return fmt.Errorf("%w: a zone with this name exists", ErrConflict)
	case strings.Contains(msg, "geometry") || strings.Contains(msg, "GeoJSON") || strings.Contains(msg, "self-intersection"):
		return invalidf("the shape isn't a valid area; don't cross the lines")
	}
	return err
}
