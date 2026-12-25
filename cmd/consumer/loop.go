package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/event"
	"todo-service/pgstore"
)

type messageSource interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
}

type todoStore interface {
	DeleteContext(context.Context, string) (bool, error)
	AddWithID(id, title string, createdAt time.Time, dueDate string) error
}

var (
	_ messageSource = (*kafka.Reader)(nil)
	_ todoStore     = (*pgstore.Store)(nil)
)

// consumer materializes todo events into the store. A message that
// cannot be saved is retried in place (capped backoff): a Kafka group
// offset is a high-water mark, so moving on would lose it for good.
type consumer struct {
	created, deleted string
	src              messageSource
	store            todoStore
	invalidate       func(context.Context) error
	base, max        time.Duration // backoff between failed saves
}

// Run handles messages until fetching fails or ctx ends.
func (c *consumer) Run(ctx context.Context) error {
	for {
		msg, err := c.src.FetchMessage(ctx)
		if err != nil {
			return fmt.Errorf("fetch message: %w", err)
		}
		if err := c.handle(ctx, msg); err != nil {
			return fmt.Errorf("handle message: %w", err)
		}
	}
}

// handle returns an error only when ctx ends while a save is being retried;
// skipped-message, cache and commit failures are logged.
func (c *consumer) handle(ctx context.Context, msg kafka.Message) error {
	write, reason := c.decode(msg)
	if reason != "" {
		log.Printf("skip %s message at offset %d", reason, msg.Offset)
	} else {
		if err := c.persist(ctx, write); err != nil {
			return fmt.Errorf("persist offset %d: %w", msg.Offset, err)
		}
		// Redis TTL bounds staleness even when eviction fails.
		if err := c.invalidate(ctx); err != nil {
			log.Printf("invalidate durable list at offset %d: %v", msg.Offset, err)
		}
	}
	if msg.Topic == c.deleted {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	if err := c.src.CommitMessages(ctx, msg); err != nil {
		log.Printf("commit offset %d: %v", msg.Offset, err)
	}
	return nil
}

// Decode once so every retry applies the same validated operation.
func (c *consumer) decode(msg kafka.Message) (func(context.Context) error, string) {
	switch msg.Topic {
	case c.deleted:
		var evt event.TodoDeleted
		if err := json.Unmarshal(msg.Value, &evt); err != nil {
			return nil, "malformed"
		}
		if !evt.Valid() {
			return nil, "invalid"
		}
		return func(ctx context.Context) error {
			attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if _, err := c.store.DeleteContext(attempt, evt.ID); err != nil {
				return fmt.Errorf("delete todo: %w", err)
			}
			return nil
		}, ""
	case c.created:
		var evt event.TodoCreated
		if err := json.Unmarshal(msg.Value, &evt); err != nil {
			return nil, "malformed"
		}
		if !evt.Valid() {
			return nil, "invalid"
		}
		return func(context.Context) error {
			if err := c.store.AddWithID(evt.ID, evt.Title, evt.CreatedAt, string(evt.DueDate)); err != nil {
				return fmt.Errorf("insert todo: %w", err)
			}
			return nil
		}, ""
	default:
		return nil, "unexpected topic"
	}
}

func (c *consumer) persist(ctx context.Context, write func(context.Context) error) error {
	for attempt := 0; ; attempt++ {
		err := write(ctx)
		if err == nil {
			return nil
		}
		delay := backoffDelay(attempt, c.base, c.max)
		log.Printf("persist todo failed, retrying in %s", delay)
		if err := wait(ctx, delay); err != nil {
			return fmt.Errorf("wait for retry: %w", err)
		}
	}
}

// backoffDelay is base doubled per attempt, capped at max.
func backoffDelay(attempt int, base, max time.Duration) time.Duration {
	d := base
	for i := 0; i < attempt && d < max; i++ {
		d *= 2
	}
	return min(d, max)
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
