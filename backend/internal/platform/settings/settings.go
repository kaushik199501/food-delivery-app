// Package settings keeps admin-managed business rules (fees, offer timeouts)
// in the owning service's own `settings` table as one JSON document per key.
//
// Reads are cached for a short TTL, so every instance picks up a change
// within that time without a restart. A stored document is decoded on top of
// the built-in defaults, so a rule added later has a value until an admin
// sets one. If the database can't be read, the last good value (or the
// defaults) keeps the service running.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Validator is implemented by settings types that check their own values.
type Validator interface{ Validate() error }

// ErrInvalid wraps a validation failure, so handlers can answer 400.
var ErrInvalid = errors.New("invalid settings")

// Backend reads and writes one service's settings table (its sqlc queries).
type Backend struct {
	Get func(ctx context.Context, key string) ([]byte, error)
	Put func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error
}

// Store is the cached view of one key.
type Store[T any] struct {
	key      string
	backend  Backend
	defaults func() T
	ttl      time.Duration
	log      *slog.Logger
	now      func() time.Time

	mu     sync.Mutex
	value  T
	loaded time.Time
	ok     bool
}

// New returns a store for key. defaults must return a fresh value each call.
func New[T any](key string, b Backend, defaults func() T, ttl time.Duration, log *slog.Logger) *Store[T] {
	return &Store[T]{key: key, backend: b, defaults: defaults, ttl: ttl, log: log, now: time.Now}
}

// Get returns the current value, reading the table at most once per TTL.
func (s *Store[T]) Get(ctx context.Context) T {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ok && s.now().Sub(s.loaded) < s.ttl {
		return s.value
	}
	v, err := s.read(ctx)
	if err != nil {
		s.log.Warn("settings: read failed; using last known value", "key", s.key, "err", err)
		if !s.ok {
			return s.defaults()
		}
		return s.value
	}
	s.value, s.loaded, s.ok = v, s.now(), true
	return v
}

func (s *Store[T]) read(ctx context.Context) (T, error) {
	v := s.defaults()
	raw, err := s.backend.Get(ctx, s.key)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return s.defaults(), fmt.Errorf("settings %s: %w", s.key, err)
	}
	return v, nil
}

// Put validates and saves v, and serves it from this instance at once.
func (s *Store[T]) Put(ctx context.Context, v T, by uuid.UUID) error {
	if val, ok := any(v).(Validator); ok {
		if err := val.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := s.backend.Put(ctx, s.key, raw, uuid.NullUUID{UUID: by, Valid: by != uuid.Nil}); err != nil {
		return err
	}
	s.mu.Lock()
	s.value, s.loaded, s.ok = v, s.now(), true
	s.mu.Unlock()
	return nil
}
