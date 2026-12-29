package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
)

// Menu visits and similar outlets (#47) against real Postgres, rolled back.
func TestVisitsAndPeers(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	add := func(cuisine string, dLat float64, cost int) (id uuid.UUID) {
		must(tx.QueryRow(ctx, `INSERT INTO catalog.restaurants (slug, name, address, area, location, avg_cost_for_two_paise, cuisines)
			VALUES ('v-'||gen_random_uuid(), 'V', 'x', 'Test Area', ST_SetSRID(ST_MakePoint(87.4, $1), 4326)::geography, $2, ARRAY['snacks', $3::text]) RETURNING id`,
			23.4+dLat, cost, cuisine).Scan(&id))
		return id
	}
	one := add("bengali", 0, 40000)
	v := NewVisits(tx, cache.NewMemory(), "secret", slog.New(slog.NewTextHandler(io.Discard, nil)))
	now := time.Date(2027, 1, 5, 12, 0, 0, 0, Kolkata)
	v.now = func() time.Time { return now }
	asha, guest := Visitor{UserID: uuid.New()}, Visitor{Address: "1.2.3.4", Agent: "phone"}

	for _, who := range []Visitor{asha, asha, guest, guest} { // each person once
		must(v.Seen(ctx, one, StepMenu, who))
	}
	must(v.Seen(ctx, one, StepCart, asha))
	must(v.Seen(ctx, uuid.New(), StepMenu, asha)) // no such restaurant: must not spoil the batch
	if err := v.Seen(ctx, one, "pay", asha); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	must(v.flush(ctx))
	now = now.AddDate(0, 0, 1)
	must(v.Seen(ctx, one, StepMenu, asha)) // a new day counts again
	must(v.flush(ctx))
	must(v.Seen(ctx, one, StepCart, guest)) // straight to a cart from yesterday
	must(v.flush(ctx))
	got, err := v.Days(ctx, one, 30)
	must(err)
	if len(got) != 2 || got[0] != (MenuVisitDay{"2027-01-05", 2, 1}) || got[1] != (MenuVisitDay{"2027-01-06", 2, 1}) {
		t.Fatalf("%+v", got)
	}
	if got, _ := v.Days(ctx, one, 1); len(got) != 1 {
		t.Fatalf("today only: %+v", got)
	}
	if _, err := v.Days(ctx, one, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}

	near, dear, far := add("tea", 0.01, 60000), add("bengali", 0.02, 90000), add("bengali", 0.2, 40000)
	rows, err := v.q.SimilarOutlets(ctx, one)
	must(err)
	alike := map[uuid.UUID]bool{}
	for _, r := range rows {
		alike[r.ID] = r.Alike
	}
	if _, ok := alike[far]; ok || !alike[near] || alike[dear] || len(rows) != 2 {
		t.Fatalf("peers %+v", rows)
	}
}
