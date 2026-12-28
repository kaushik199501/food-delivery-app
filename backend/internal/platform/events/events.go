// Package events publishes and consumes Kafka messages.
package events

import (
	"context"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
)

// NewProducer connects to the brokers in a comma-separated list.
func NewProducer(brokers string) (*kgo.Client, error) {
	return kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.AllowAutoTopicCreation(),
		kgo.RequiredAcks(kgo.AllISRAcks()),
	)
}

// NewConsumer joins group and reads topics from the start the first time.
func NewConsumer(brokers, group string, topics ...string) (*kgo.Client, error) {
	return kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topics...),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.AllowAutoTopicCreation(),
	)
}

// Consume calls handle for each record and commits after each successful
// batch. A handler error stops the loop so the record is retried on restart
// (handlers must be idempotent).
func Consume(ctx context.Context, cl *kgo.Client, handle func(context.Context, *kgo.Record) error) error {
	for {
		fetches := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			return errs[0].Err
		}
		var err error
		fetches.EachRecord(func(r *kgo.Record) {
			if err == nil {
				err = handle(ctx, r)
			}
		})
		if err != nil {
			return err
		}
		if err := cl.CommitUncommittedOffsets(ctx); err != nil {
			return err
		}
	}
}
