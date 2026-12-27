package orders

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kgo"
)

// RunOutbox publishes outbox rows to Kafka until ctx ends. Rows are claimed
// with SKIP LOCKED, so several instances can run it safely; delivery is
// at-least-once, and consumers de-duplicate by order ID and status.
func (s *Service) RunOutbox(ctx context.Context, producer *kgo.Client) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		n, err := s.publishBatch(ctx, producer)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("orders: outbox publish failed; will retry", "err", err)
		}
		if n > 0 {
			continue // drain quickly while there is a backlog
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) publishBatch(ctx context.Context, producer *kgo.Client) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rows, err := q.ClaimOutbox(ctx, 100)
		if err != nil || len(rows) == 0 {
			return err
		}
		recs := make([]*kgo.Record, len(rows))
		ids := make([]int64, len(rows))
		for i, r := range rows {
			recs[i] = &kgo.Record{Topic: r.Topic, Key: []byte(r.Key), Value: r.Payload}
			ids[i] = r.ID
		}
		if err := producer.ProduceSync(ctx, recs...).FirstErr(); err != nil {
			return err
		}
		n = len(rows)
		return q.MarkOutboxPublished(ctx, ids)
	})
	return n, err
}
