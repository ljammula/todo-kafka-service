//go:build integration

package pgstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// These tests require the docker-compose Postgres service to be up
// (`docker compose up -d postgres`) and TODO_DATABASE_URL set to reach it
// -- see the repo's own Makefile "verify" target. Excluded from the
// default `go test ./...` run (no "integration" build tag) so nothing
// else needs Docker.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TODO_DATABASE_URL")
	if dsn == "" {
		t.Skip("TODO_DATABASE_URL not set; run via `make verify`")
	}
	s, err := New(dsn)
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.db.Exec(`TRUNCATE todos, deleted_todos`); err != nil {
		t.Fatalf("reset todo tables: %v", err)
	}
	return s
}

func TestAddWithIDAndGet(t *testing.T) {
	s := openTestStore(t)

	if err := s.AddWithID("t1", "buy milk", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID: %v", err)
	}

	got, ok, err := s.Get("t1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !ok || got.Title != "buy milk" {
		t.Fatalf("unexpected get result: ok=%v got=%+v", ok, got)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("expected created_at to be set by the database")
	}
}

func TestAddWithIDIsIdempotent(t *testing.T) {
	s := openTestStore(t)

	if err := s.AddWithID("t1", "first title", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID (first): %v", err)
	}
	// Simulates Kafka redelivering the same message -- must not error and
	// must not overwrite the existing row.
	if err := s.AddWithID("t1", "second title", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID (redelivery): %v", err)
	}

	got, ok, err := s.Get("t1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !ok || got.Title != "first title" {
		t.Fatalf("expected the first write to win, got ok=%v got=%+v", ok, got)
	}
}

func TestUpdateAndDelete(t *testing.T) {
	s := openTestStore(t)

	if err := s.AddWithID("t1", "old title", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID: %v", err)
	}

	updated, ok, err := s.Update("t1", "new title", true)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !ok || updated.Title != "new title" || !updated.Done {
		t.Fatalf("unexpected update result: ok=%v updated=%+v", ok, updated)
	}

	deleted, err := s.Delete("t1")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !deleted {
		t.Fatal("expected Delete to report a row was removed")
	}

	_, ok, err = s.Get("t1")
	if err != nil {
		t.Fatalf("Get after delete: %v", err)
	}
	if ok {
		t.Fatal("expected todo to be gone after Delete")
	}
}

// TestAddWithIDKeepsGivenCreatedAt: the event's own timestamp, not the
// insert time, orders the list -- so "b", created first but inserted
// second (a consumer backlog), still lists first.
func TestAddWithIDKeepsGivenCreatedAt(t *testing.T) {
	s := openTestStore(t)
	earlier := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if err := s.AddWithID("a", "a", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID a: %v", err)
	}
	if err := s.AddWithID("b", "b", earlier, ""); err != nil {
		t.Fatalf("AddWithID b: %v", err)
	}

	got, ok, err := s.Get("b")
	if err != nil || !ok || !got.CreatedAt.Equal(earlier) {
		t.Fatalf("Get b: ok=%v err=%v created_at=%v, want %v", ok, err, got.CreatedAt, earlier)
	}
	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].ID != "b" || list[1].ID != "a" {
		t.Fatalf("expected b (created earlier) before a, got %+v", list)
	}
}

func TestListOrdering(t *testing.T) {
	s := openTestStore(t)

	if err := s.AddWithID("a", "a", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID a: %v", err)
	}
	if err := s.AddWithID("b", "b", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID b: %v", err)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].Title != "a" || list[1].Title != "b" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func requireAbsent(t *testing.T, s *Store, id string) {
	t.Helper()
	if _, ok, err := s.Get(id); err != nil || ok {
		t.Fatalf("Get %s: ok=%v err=%v, want absent", id, ok, err)
	}
}

// TestDeleteOrderAndReplay: whatever order and however often the create and
// delete of one id are applied, once both were applied the todo is absent.
func TestDeleteOrderAndReplay(t *testing.T) {
	const (
		c = "create"
		d = "delete"
	)
	cases := map[string][]string{
		"delete before create":             {d, c},
		"create then delete":               {c, d},
		"delete, create, both redelivered": {d, c, d, c, c, d},
		"create, delete, create replayed":  {c, d, c, c},
		"delete repeated before create":    {d, d, d, c},
	}
	for name, events := range cases {
		t.Run(name, func(t *testing.T) {
			s := openTestStore(t)
			for _, e := range events {
				switch e {
				case c:
					if err := s.AddWithID("t1", "x", time.Time{}, ""); err != nil {
						t.Fatalf("AddWithID: %v", err)
					}
				case d:
					if _, err := s.Delete("t1"); err != nil {
						t.Fatalf("Delete: %v", err)
					}
				}
			}
			requireAbsent(t, s, "t1")
		})
	}
}

// TestDeleteSurvivesRestart: the memory of a delete lives in Postgres, so a
// new Store (a restarted consumer) between the two events still honours it.
func TestDeleteSurvivesRestart(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Delete("t1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	restarted, err := New(os.Getenv("TODO_DATABASE_URL"))
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	defer restarted.Close()
	if err := restarted.AddWithID("t1", "x", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID: %v", err)
	}
	requireAbsent(t, restarted, "t1")
}

func TestDeleteReportsRemovedRow(t *testing.T) {
	s := openTestStore(t)
	if removed, err := s.Delete("none"); err != nil || removed {
		t.Fatalf("Delete of unknown id: removed=%v err=%v, want false", removed, err)
	}
	if err := s.AddWithID("other", "x", time.Time{}, ""); err != nil {
		t.Fatalf("AddWithID: %v", err)
	}
	if removed, err := s.Delete("other"); err != nil || !removed {
		t.Fatalf("Delete: removed=%v err=%v, want true", removed, err)
	}
}

// TestConcurrentCreateAndDelete: two consumers applying the two events of
// one id at the same moment must never leave the row behind.
func TestConcurrentCreateAndDelete(t *testing.T) {
	s := openTestStore(t)
	other, err := New(os.Getenv("TODO_DATABASE_URL"))
	if err != nil {
		t.Fatalf("second consumer: %v", err)
	}
	defer other.Close()

	const n = 100
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("c%d", i)
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			errs <- s.AddWithID(id, "x", time.Time{}, "")
		}()
		go func() {
			defer wg.Done()
			<-start
			_, err := other.Delete(id)
			errs <- err
		}()
		close(start)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent write: %v", err)
		}
	}
	list, err := s.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("List: %+v err=%v, want empty", list, err)
	}
}

func TestNewLimitsOpenConnections(t *testing.T) {
	s := openTestStore(t)
	if got := s.db.Stats().MaxOpenConnections; got != maxOpenConns {
		t.Fatalf("MaxOpenConnections = %d, want %d", got, maxOpenConns)
	}
}

func TestConnectionLimit(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, s *Store, release func())
	}{
		{"caller waits, then succeeds", func(t *testing.T, s *Store, release func()) {
			done := make(chan error, 1)
			go func() { done <- s.AddWithID("wait1", "waits", time.Time{}, "") }()
			select {
			case err := <-done:
				t.Fatalf("call returned while the pool was exhausted: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			release()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("AddWithID after release: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("AddWithID still waiting after a connection was released")
			}
			if _, ok, err := s.Get("wait1"); err != nil || !ok {
				t.Fatalf("row missing after waiting caller: ok=%v err=%v", ok, err)
			}
		}},
		{"cancelled ListPage returns", func(t *testing.T, s *Store, _ func()) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			if _, _, err := s.ListPage(ctx, PageRequest{Limit: 10}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("ListPage err = %v, want DeadlineExceeded", err)
			}
		}},
		{"cancelled DeleteContext", func(t *testing.T, s *Store, _ func()) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := s.DeleteContext(ctx, "x"); !errors.Is(err, context.Canceled) {
				t.Fatalf("DeleteContext err = %v, want Canceled", err)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, err := open(os.Getenv("TODO_DATABASE_URL"), 2)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			t.Cleanup(func() { s.Close() })
			if _, err := s.db.Exec(`TRUNCATE todos, deleted_todos`); err != nil {
				t.Fatalf("reset: %v", err)
			}
			var held []*sql.Conn
			var once sync.Once
			release := func() {
				once.Do(func() {
					for _, c := range held {
						c.Close()
					}
				})
			}
			for i := 0; i < 2; i++ {
				c, err := s.db.Conn(context.Background())
				if err != nil {
					t.Fatalf("hold connection: %v", err)
				}
				held = append(held, c)
			}
			defer release()
			tc.run(t, s, release)
			release()
			if err := s.AddWithID("after", "still works", time.Time{}, ""); err != nil {
				t.Fatalf("store unusable after case (leaked connection?): %v", err)
			}
		})
	}
}

// TestAddWithIDStoresDueDate reads the column itself first, so a mistake in
// both the write and the read cannot cancel out.
func TestAddWithIDStoresDueDate(t *testing.T) {
	for _, tc := range []struct{ name, dueDate string }{
		{"with a date", "2026-12-31"},
		{"without", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			if err := s.AddWithID("t1", "pay rent", time.Time{}, tc.dueDate); err != nil {
				t.Fatalf("AddWithID: %v", err)
			}

			var stored sql.NullTime
			if err := s.db.QueryRow(`SELECT due_date FROM todos WHERE id = 't1'`).Scan(&stored); err != nil {
				t.Fatalf("read due_date column: %v", err)
			}
			if stored.Valid != (tc.dueDate != "") || stored.Valid && stored.Time.Format(time.DateOnly) != tc.dueDate {
				t.Errorf("stored due_date = %+v, want %q", stored, tc.dueDate)
			}

			got, ok, err := s.Get("t1")
			if err != nil || !ok || got.DueDate != tc.dueDate {
				t.Errorf("Get: ok=%v err=%v todo=%+v, want due date %q", ok, err, got, tc.dueDate)
			}
			list, err := s.List()
			if err != nil || len(list) != 1 || list[0].DueDate != tc.dueDate {
				t.Errorf("List: err=%v todos=%+v, want due date %q", err, list, tc.dueDate)
			}
			page, _, err := s.ListPage(t.Context(), PageRequest{Limit: 1})
			if err != nil || len(page) != 1 || page[0].DueDate != tc.dueDate {
				t.Errorf("ListPage: err=%v todos=%+v, want due date %q", err, page, tc.dueDate)
			}
			updated, ok, err := s.Update("t1", "paid", true)
			if err != nil || !ok || updated.DueDate != tc.dueDate {
				t.Errorf("Update: ok=%v err=%v todo=%+v, want due date %q", ok, err, updated, tc.dueDate)
			}
		})
	}
}
