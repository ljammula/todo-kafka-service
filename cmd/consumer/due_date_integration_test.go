//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/event"
	"todo-service/pgstore"
)

// TestRunStoresDueDate feeds raw events to a consumer that writes to the real
// Postgres, then reads the rows with plain SQL.
func TestRunStoresDueDate(t *testing.T) {
	dsn := os.Getenv("TODO_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TODO_DATABASE_URL not set; run via `make verify-integration`")
	}
	store, err := pgstore.New(dsn)
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	const createdAt = "2026-01-02T03:04:05Z"
	prefix := fmt.Sprintf("consumer-due-date-%d-", time.Now().UnixNano())
	cases := []struct {
		name, dueDate string // dueDate is raw JSON; "" leaves the key out
		stored        bool
		want          string
	}{
		{"dated", `"2026-12-31"`, true, "2026-12-31"},
		{"event from before the field", "", true, ""},
		{"not a real day", `"2026-02-29"`, false, ""},
		{"year postgres refuses", `"0000-01-01"`, false, ""},
		{"after the bad ones", `"2027-01-01"`, true, "2027-01-01"},
	}
	w := &fakeWorld{}
	for i, tc := range cases {
		id := fmt.Sprint(prefix, i)
		raw := fmt.Sprintf(`{"id":%q,"title":"x","created_at":%q`, id, createdAt)
		if tc.dueDate != "" {
			raw += `,"due_date":` + tc.dueDate
		}
		w.queue = append(w.queue, kafka.Message{Topic: event.TodosCreatedTopic, Key: []byte(id), Value: []byte(raw + "}")})
		t.Cleanup(func() {
			if _, err := db.Exec(`DELETE FROM todos WHERE id = $1`, id); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		})
	}

	c := newConsumer(w, nil)
	c.store = store
	// A save that Postgres refuses is retried forever; the deadline turns
	// that into a failure.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := c.Run(ctx); !errors.Is(err, io.EOF) {
		t.Fatalf("Run err = %v, want io.EOF from the empty source", err)
	}

	if len(w.commits) != len(cases) {
		t.Errorf("commits = %v, want all %d messages", w.commits, len(cases))
	}
	wantCreated, err := time.Parse(time.RFC3339, createdAt)
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var created time.Time
			var due sql.NullTime
			err := db.QueryRow(`SELECT created_at, due_date FROM todos WHERE id = $1`, fmt.Sprint(prefix, i)).Scan(&created, &due)
			if !tc.stored {
				if !errors.Is(err, sql.ErrNoRows) {
					t.Fatalf("read row: err = %v, want no row", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("read row: %v", err)
			}
			if !created.Equal(wantCreated) {
				t.Errorf("created_at = %v, want %v", created, wantCreated)
			}
			if due.Valid != (tc.want != "") || due.Valid && due.Time.Format(time.DateOnly) != tc.want {
				t.Errorf("due_date = %+v, want %q", due, tc.want)
			}
		})
	}
}
