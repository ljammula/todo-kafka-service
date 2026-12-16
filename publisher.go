package main

import (
	"context"

	"todo-service/event"
)

// EventPublisher is the seam between handleTodos' POST case and the real
// Kafka producer, so main_test.go's unit tests never need a live broker --
// the same injectable-dependency shape this repo's own reason for existing
// (as a software-factory fixture) already uses throughout, e.g.
// software-factory's queueRunner.
type EventPublisher interface {
	Publish(ctx context.Context, evt event.TodoCreated) error
}

// noopPublisher is the server's publisher when KAFKA_BROKERS is unset, so a
// run without Kafka behaves exactly as before Kafka was added.

type noopPublisher struct{}

func (noopPublisher) Publish(context.Context, event.TodoCreated) error { return nil }
