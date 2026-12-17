package main

import (
	"context"
	"fmt"
	"time"

	"todo-service/event"
)

type deleteService struct {
	todos     *Store
	publisher EventPublisher
}

func (d deleteService) delete(ctx context.Context, id string) (bool, error) {
	if _, ok := d.todos.Get(id); !ok {
		return false, nil
	}
	evt := event.TodoDeleted{ID: id, DeletedAt: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if err := d.publisher.PublishDeleted(ctx, evt); err != nil {
		return false, fmt.Errorf("publish todo deletion: %w", err)
	}
	return d.todos.Delete(id), nil
}
