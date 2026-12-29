package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/geo"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Scheduled orders (#35) and pickup (#36): which half-hour slots a customer
// can pick, and whether a kitchen lets people collect.

const (
	slotLength = 30 * time.Minute
	// slotDays is today and the two days after it.
	slotDays = 3
	// acceptMinutes gives the kitchen time to notice and accept an order.
	acceptMinutes = 10
	// conditionsHold: busy kitchens, zone delays and pauses only matter for
	// slots this soon.
	conditionsHold = 2 * time.Hour
)

// leadMinutes is how long before a slot the kitchen must start.
func leadMinutes(r catalogdb.GetRestaurantRow, to *geo.Point, pickup bool) int {
	prep := int(r.PrepTimeMinutes)
	if pickup || to == nil {
		return prep
	}
	return geo.ETAMinutes(prep, geo.DistanceM(r.Lat, r.Lng, to.Lat, to.Lng))
}

// openAt is whether the restaurant's hours cover t.
func (s *Service) openAt(ctx context.Context, id uuid.UUID, t time.Time) (OpenState, error) {
	hours, err := s.q.ListHours(ctx, []uuid.UUID{id})
	if err != nil {
		return OpenState{}, err
	}
	return OpenAt(slotsFromRows(hours)[id], t), nil
}

// OrderSlot is a half hour in which the food arrives (or is ready to collect).
type OrderSlot struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// OrderSlots lists the slots a customer can pick: the kitchen is open when it
// would start cooking, and there is time to accept, cook and travel.
func OrderSlots(hours []Slot, lead int, now time.Time) []OrderSlot {
	out := []OrderSlot{}
	k := now.In(Kolkata)
	end := time.Date(k.Year(), k.Month(), k.Day()+slotDays, 0, 0, 0, 0, Kolkata)
	first := now.Add(time.Duration(lead+acceptMinutes) * time.Minute)
	t := first.Truncate(slotLength) // half hours are the same in IST and UTC
	if t.Before(first) {
		t = t.Add(slotLength)
	}
	for ; t.Before(end); t = t.Add(slotLength) {
		if OpenAt(hours, t.Add(-time.Duration(lead)*time.Minute)).OpenNow {
			out = append(out, OrderSlot{Start: t, End: t.Add(slotLength)})
		}
	}
	return out
}

// RestaurantSlots is OrderSlots for one restaurant and address. Two queries.
func (s *Service) RestaurantSlots(ctx context.Context, id uuid.UUID, to *geo.Point, pickup bool) ([]OrderSlot, error) {
	r, err := s.q.GetRestaurant(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !r.IsAcceptingOrders || pickup && !r.OffersPickup {
		return []OrderSlot{}, nil
	}
	hours, err := s.q.ListHours(ctx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	return OrderSlots(slotsFromRows(hours)[id], leadMinutes(r, to, pickup), s.now()), nil
}

// SetPickup lets customers collect at the counter, or stops it.
func (s *Service) SetPickup(ctx context.Context, id uuid.UUID, on bool) error {
	n, err := s.q.SetRestaurantPickup(ctx, catalogdb.SetRestaurantPickupParams{OffersPickup: on, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.InvalidateRestaurant(ctx, id)
}

// slots is GET /v1/restaurants/{id}/slots?lat=&lng= (or ?pickup=true).
func (h *Handler) slots(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	q := r.URL.Query()
	pickup := q.Get("pickup") == "true"
	var to *geo.Point
	if !pickup {
		lat, err1 := strconv.ParseFloat(q.Get("lat"), 64)
		lng, err2 := strconv.ParseFloat(q.Get("lng"), 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "lat and lng are required for delivery")
			return
		}
		to = &geo.Point{Lat: lat, Lng: lng}
	}
	out, err := h.svc.RestaurantSlots(r.Context(), id, to, pickup)
	h.done(w, err, map[string]any{"slots": out})
}

func (h *Handler) setPickup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	if !canManage(r, id) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "you don't manage this restaurant")
		return
	}
	var b struct {
		OffersPickup *bool `json:"offers_pickup"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b); err != nil || b.OffersPickup == nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "offers_pickup (true or false) is required")
		return
	}
	h.done(w, h.svc.SetPickup(r.Context(), id, *b.OffersPickup), map[string]any{"offers_pickup": *b.OffersPickup})
}
