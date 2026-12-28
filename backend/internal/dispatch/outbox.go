package dispatch

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kgo"
)

// RunOutbox publishes dispatch.outbox rows (rider money events) to Kafka
// until ctx ends. Same pattern as the orders outbox: claimed with SKIP
// LOCKED, at-least-once; the ledger books each event once by its ref.
func (s *Service) RunOutbox(ctx context.Context, producer *kgo.Client) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		n, err := s.publishBatch(ctx, producer)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("dispatch: outbox publish failed; will retry", "err", err)
		}
		if n > 0 {
			continue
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
