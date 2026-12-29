package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
)

// TopicRated carries a restaurant's new rating from orders (#28).
const TopicRated = "order.rated"

type ratedEvent struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Rating       float64   `json:"rating"`
	RatingCount  int32     `json:"rating_count"`
	At           time.Time `json:"at"`
}

// HandleRated keeps a restaurant's rating (shown on cards, used for "Rating
// 4+" and sorting) in step with its customers' ratings. Unreadable messages
// are logged and skipped; database errors are retried.
func (s *Service) HandleRated(ctx context.Context, value []byte) error {
	var e ratedEvent
	if err := json.Unmarshal(value, &e); err != nil || e.RestaurantID == uuid.Nil || e.Rating < 0 || e.Rating > 5 || e.RatingCount < 0 {
		s.log.Warn("catalog: bad rating event", "err", err)
		return nil
	}
	n, err := s.q.SetRestaurantRating(ctx, catalogdb.SetRestaurantRatingParams{
		ID: e.RestaurantID, Rating: math.Round(e.Rating*10) / 10, RatingCount: e.RatingCount,
	})
	if err != nil || n == 0 {
		return err
	}
	return s.InvalidateRestaurant(ctx, e.RestaurantID)
}

// TopicMissed is sent by orders when a restaurant keeps missing orders (#29).
const TopicMissed = "restaurant.missed"

type missedEvent struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Misses       int       `json:"misses"`
	Pause        bool      `json:"pause"`
}

// HandleMissed stops taking orders for a restaurant that missed too many in
// a row, so more customers aren't left waiting. The kitchen turns itself back
// on from its dashboard once someone is there.
func (s *Service) HandleMissed(ctx context.Context, value []byte) error {
	var e missedEvent
	if err := json.Unmarshal(value, &e); err != nil || e.RestaurantID == uuid.Nil {
		s.log.Warn("catalog: bad missed-orders event", "err", err)
		return nil
	}
	if !e.Pause {
		return nil
	}
	err := s.SetAccepting(ctx, e.RestaurantID, false)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err == nil {
		s.log.Info("catalog: restaurant paused after missed orders", "restaurant", e.RestaurantID, "misses", e.Misses)
	}
	return err
}

// TopicOrder carries every order change; delivered ones count towards ads (#46).
const TopicOrder = "order.status_changed"

// HandleOrder credits a delivered order to the ad that led to it.
func (s *Service) HandleOrder(ctx context.Context, value []byte) error {
	var e orderEvent
	if err := json.Unmarshal(value, &e); err != nil {
		s.log.Warn("catalog: bad order event", "err", err)
		return nil
	}
	if s.ads == nil {
		return nil
	}
	return s.ads.Delivered(ctx, e)
}

// HandleEvent routes a Kafka record from the catalog's topics.
func (s *Service) HandleEvent(ctx context.Context, topic string, value []byte) error {
	switch topic {
	case TopicRated:
		return s.HandleRated(ctx, value)
	case TopicMissed:
		return s.HandleMissed(ctx, value)
	case TopicOrder:
		return s.HandleOrder(ctx, value)
	}
	return nil
}
