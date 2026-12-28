package catalog

import (
	"context"
	"encoding/json"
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
