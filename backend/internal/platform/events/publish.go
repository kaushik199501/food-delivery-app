package events

import (
	"context"
	"encoding/json"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Publisher sends JSON messages straight to Kafka (no outbox). Use it only
// for notifications that are safe to lose, such as "refresh your screen".
type Publisher struct{ Client *kgo.Client }

func (p Publisher) Publish(ctx context.Context, topic, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return p.Client.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(key), Value: b}).FirstErr()
}
