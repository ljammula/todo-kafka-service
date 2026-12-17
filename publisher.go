package main

import (
	"context"

	"todo-service/event"
)

// EventPublisher queues todo changes before the API applies them locally.
type EventPublisher interface {
	PublishDeleted(ctx context.Context, evt event.TodoDeleted) error
	Publish(ctx context.Context, evt event.TodoCreated) error
}

// noopPublisher keeps writes local when KAFKA_BROKERS is unset.
type noopPublisher struct{}

func (noopPublisher) Publish(context.Context, event.TodoCreated) error        { return nil }
func (noopPublisher) PublishDeleted(context.Context, event.TodoDeleted) error { return nil }
