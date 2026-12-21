package identity

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// limiter counts events per key in fixed windows using Redis INCR + EXPIRE.
type limiter struct{ rdb *redis.Client }

// hit records one event and reports whether the count is now over max.
func (l limiter) hit(ctx context.Context, key string, max int64, window time.Duration) (bool, error) {
	pipe := l.rdb.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return incr.Val() > max, nil
}

func (l limiter) count(ctx context.Context, key string) (int64, error) {
	n, err := l.rdb.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return n, err
}

func (l limiter) reset(ctx context.Context, key string) error { return l.rdb.Del(ctx, key).Err() }

// once sets key if absent; false means it was already set (used to stop
// a TOTP code being replayed inside its validity window).
func (l limiter) once(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return l.rdb.SetNX(ctx, key, 1, ttl).Result()
}
