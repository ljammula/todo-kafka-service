// Package event holds the wire format shared between the API (main.go,
// which publishes) and cmd/consumer (which reads) -- the two processes
// can't share package main directly, so this is their contract.
package event

import (
	"strings"
	"time"
)

// TodoCreated is published to TodosCreatedTopic on a successful
// POST /todos, and consumed by cmd/consumer to materialize the same todo
// into Postgres.
type TodoCreated struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// CreatedAt is when the API accepted the todo, stored as the row's
	// created_at so a consumer backlog or replay can't reorder todos. Zero
	// for events published before the field existed; the consumer then
	// falls back to the insert time.
	CreatedAt time.Time `json:"created_at,omitzero"`
}

// Valid reports whether e can be stored: it has an id and a title that is
// not blank. A whitespace-only id is accepted (only empty is rejected).
func (e TodoCreated) Valid() bool {
	return e.ID != "" && strings.TrimSpace(e.Title) != ""
}

// TodosCreatedTopic is the Kafka topic TodoCreated events are published to.
const TodosCreatedTopic = "todos.created"

type TodoDeleted struct {
	ID        string    `json:"id"`
	DeletedAt time.Time `json:"deleted_at"`
}

func (e TodoDeleted) Valid() bool {
	return strings.TrimSpace(e.ID) != "" && !e.DeletedAt.IsZero()
}

const TodosDeletedTopic = "todos.deleted"

// Known reports whether eventType is one of the event types this package
// defines, named by their default topics. An overridden topic name is not one.
func Known(eventType string) bool {
	return eventType == TodosCreatedTopic || eventType == TodosDeletedTopic
}

// Topics isolates delete events when deployments override the create topic.
func Topics(override string) (created, deleted string) {
	if override == "" || override == TodosCreatedTopic {
		return TodosCreatedTopic, TodosDeletedTopic
	}
	return override, override + ".deleted"
}
