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
	AddWithID(id, title string, createdAt time.Time) error
}

var (
	_ messageSource = (*kafka.Reader)(nil)
	_ todoStore     = (*pgstore.Store)(nil)
)

// consumer materializes TodoCreated events into the store. A message that
// cannot be saved is retried in place (capped backoff): a Kafka group
// offset is a high-water mark, so moving on would lose it for good.
type consumer struct {
	src        messageSource
	store      todoStore
	invalidate func(context.Context) error
	base, max  time.Duration // backoff between failed saves
}

// Run handles messages until fetching fails or ctx ends.
func (c *consumer) Run(ctx context.Context) error {
	for {
		msg, err := c.src.FetchMessage(ctx)
		if err != nil {
			return fmt.Errorf("fetch message: %w", err)
		}
		if err := c.handle(ctx, msg); err != nil {
			return err
		}
	}
}

// handle returns an error only when ctx ends while a save is being retried;
// skipped-message, cache and commit failures are logged.
func (c *consumer) handle(ctx context.Context, msg kafka.Message) error {
	var evt event.TodoCreated
	if err := json.Unmarshal(msg.Value, &evt); err != nil {
		// A malformed message can never become well-formed by
		// redelivery -- commit past it rather than retrying forever.
		c.skip(ctx, msg, fmt.Sprintf("malformed (%v)", err))
		return nil
	}
	if !evt.Valid() {
		// Same reasoning: an empty id or blank title will not improve.
		c.skip(ctx, msg, "invalid")
		return nil
	}

	if err := c.persist(ctx, evt); err != nil {
		return err
	}

	// Logged, not retried: the row is already durable, and the
	// cache's own TTL bounds how long GET /todos/durable can miss it.
	if err := c.invalidate(ctx); err != nil {
		log.Printf("invalidate durable list cache after todo %s: %v", evt.ID, err)
	}

	if err := c.src.CommitMessages(ctx, msg); err != nil {
		log.Printf("commit offset for todo %s: %v", evt.ID, err)
		return nil
	}
	log.Printf("persisted todo %s (%q)", evt.ID, evt.Title)
	return nil
}

// skip logs and commits past a message that must not be saved. The body is
// not logged.
func (c *consumer) skip(ctx context.Context, msg kafka.Message, reason string) {
	log.Printf("skip %s message at offset %d", reason, msg.Offset)
	if err := c.src.CommitMessages(ctx, msg); err != nil {
		log.Printf("commit skipped message at offset %d: %v", msg.Offset, err)
	}
}

// persist saves evt, retrying until it succeeds or ctx ends. Retrying is
// safe because AddWithID is idempotent (ON CONFLICT DO NOTHING).
func (c *consumer) persist(ctx context.Context, evt event.TodoCreated) error {
	for attempt := 0; ; attempt++ {
		err := c.store.AddWithID(evt.ID, evt.Title, evt.CreatedAt)
		if err == nil {
			return nil
		}
		delay := backoffDelay(attempt, c.base, c.max)
		log.Printf("persist todo %s: %v -- retrying in %s", evt.ID, err, delay)
		if err := wait(ctx, delay); err != nil {
			return fmt.Errorf("persist todo %s: %w", evt.ID, err)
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
