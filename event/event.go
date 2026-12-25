// Package event holds the wire format shared between the API (main.go,
// which publishes) and cmd/consumer (which reads) -- the two processes
// can't share package main directly, so this is their contract.
package event

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day as YYYY-MM-DD; "" means none.
type Date string

// UnmarshalJSON accepts only a real day, so the API and the consumer cannot
// disagree on what a valid date is.
func (d *Date) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("decode date: %w", err)
	}
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return fmt.Errorf("parse date: %w", err)
	}
	// Go parses year 0000 but Postgres refuses it, and a refused insert
	// would be retried forever.
	if t.Year() < 1 {
		return errors.New("year must be 0001 or later")
	}
	*d = Date(value)
	return nil
}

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
	// DueDate is empty for a todo without one and for events published
	// before the field existed.
	DueDate Date `json:"due_date,omitempty"`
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

// Topics isolates delete events when deployments override the create topic.
func Topics(override string) (created, deleted string) {
	if override == "" || override == TodosCreatedTopic {
		return TodosCreatedTopic, TodosDeletedTopic
	}
	return override, override + ".deleted"
}
