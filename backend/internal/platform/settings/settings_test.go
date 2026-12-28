package settings

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type rules struct {
	Fee int `json:"fee"`
	Cap int `json:"cap"`
}

func (r rules) Validate() error {
	if r.Fee < 0 {
		return errors.New("fee must not be negative")
	}
	return nil
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	var stored []byte
	reads := 0
	fail := false
	b := Backend{
		Get: func(context.Context, string) ([]byte, error) {
			reads++
			if fail {
				return nil, errors.New("db down")
			}
			if stored == nil {
				return nil, pgx.ErrNoRows
			}
			return stored, nil
		},
		Put: func(_ context.Context, _ string, v []byte, _ uuid.NullUUID) error { stored = v; return nil },
	}
	clock := time.Unix(0, 0)
	s := New("pricing", b, func() rules { return rules{Fee: 25, Cap: 80} }, 30*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = func() time.Time { return clock }

	if got := s.Get(ctx); got != (rules{25, 80}) {
		t.Fatalf("defaults: %+v", got)
	}
	// A partial document keeps defaults for missing fields.
	stored = []byte(`{"fee":30}`)
	if got := s.Get(ctx); got.Fee != 25 {
		t.Fatalf("cache ignored: %+v", got)
	}
	clock = clock.Add(31 * time.Second)
	if got := s.Get(ctx); got != (rules{30, 80}) {
		t.Fatalf("after ttl: %+v", got)
	}
	if reads != 2 {
		t.Fatalf("reads = %d, want 2", reads)
	}

	if err := s.Put(ctx, rules{Fee: -1}, uuid.New()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid put: %v", err)
	}
	if err := s.Put(ctx, rules{Fee: 40, Cap: 90}, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(ctx); got != (rules{40, 90}) {
		t.Fatalf("after put: %+v", got)
	}

	// Database trouble: keep serving the last good value.
	fail = true
	clock = clock.Add(time.Minute)
	if got := s.Get(ctx); got != (rules{40, 90}) {
		t.Fatalf("on failure: %+v", got)
	}
}
