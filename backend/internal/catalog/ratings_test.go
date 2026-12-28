package catalog

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
)

func (f *fakeQuerier) SetRestaurantRating(_ context.Context, p catalogdb.SetRestaurantRatingParams) (int64, error) {
	f.calls++
	r, ok := f.restaurants[p.ID]
	if !ok {
		return 0, nil
	}
	r.Rating, r.RatingCount = p.Rating, p.RatingCount
	f.restaurants[p.ID] = r
	return 1, nil
}

func TestHandleRated(t *testing.T) {
	id := uuid.New()
	q := &fakeQuerier{restaurants: map[uuid.UUID]catalogdb.GetRestaurantRow{id: {ID: id, Name: "Thakurbari", Rating: 4.3, RatingCount: 1200}}}
	c := cache.NewMemory()
	s := NewService(q, c, time.Minute, slog.Default())
	ctx := context.Background()
	if err := c.Set(ctx, pageKey(id), []byte("old page"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.HandleRated(ctx, []byte(`{"restaurant_id":"`+id.String()+`","rating":4.55,"rating_count":2}`)); err != nil {
		t.Fatal(err)
	}
	if r := q.restaurants[id]; r.Rating != 4.6 || r.RatingCount != 2 {
		t.Fatalf("rating %+v", r)
	}
	if b, _ := c.Get(ctx, pageKey(id)); b != nil {
		t.Fatal("cached page kept")
	}
	// Bad messages are skipped, not retried.
	if err := s.HandleRated(ctx, []byte(`{"rating":9}`)); err != nil {
		t.Fatal(err)
	}
}
