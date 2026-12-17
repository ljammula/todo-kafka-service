// Package pgstore is the durable, Postgres-backed side of this service:
// the write target cmd/consumer materializes TodoCreated events into. Kept
// as its own importable package, separate from package main at the repo
// root, because both the API's own integration tests and cmd/consumer
// (a second, separate main package) need it, and a package named "main"
// cannot be imported from elsewhere.
package pgstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

// Todo is pgstore's own row shape -- deliberately not the API's Todo type
// in package main (which this package cannot import), since persistence
// and the HTTP response shape are different concerns that happen to look
// alike today.
type Todo struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
}

// Store is a connection pool against one Postgres database whose schema
// has already been migrated.
type Store struct {
	db *sql.DB
}

// New opens a connection pool against dsn. Apply migrations separately with
// `make db-migrate up` before starting the service. dsn is a standard
// postgres:// connection string, e.g.
// "postgres://todo:todo@localhost:5433/todo?sslmode=disable".
func New(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// List returns every todo, oldest first.
func (s *Store) List() ([]Todo, error) {
	rows, err := s.db.Query(`SELECT id, title, done, created_at FROM todos ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("query todos: %w", err)
	}
	todos, err := scanTodos(rows)
	if err != nil {
		return nil, fmt.Errorf("list todos: %w", err)
	}
	return todos, nil
}

func scanTodos(rows *sql.Rows) ([]Todo, error) {
	defer rows.Close()

	out := []Todo{}
	for rows.Next() {
		var t Todo
		if err := rows.Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan todo: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate todos: %w", err)
	}
	return out, nil
}

// AddWithID inserts a todo under an id the caller already generated (the
// API generates it once, publishes it in the Kafka event, and this is the
// consumer writing the same id back) rather than letting Postgres assign
// one, so the id a client saw in the POST response is the same id that
// eventually lands durably. ON CONFLICT DO NOTHING makes this idempotent
// against Kafka's own at-least-once redelivery -- cmd/consumer relies on
// that to safely retry a message it isn't sure committed. A zero createdAt
// means "unknown" and records the insert time instead.
func (s *Store) AddWithID(id, title string, createdAt time.Time) error {
	at := sql.NullTime{Time: createdAt, Valid: !createdAt.IsZero()}
	_, err := s.db.Exec(
		`INSERT INTO todos (id, title, done, created_at) VALUES ($1, $2, false, COALESCE($3, now())) ON CONFLICT (id) DO NOTHING`,
		id, title, at,
	)
	return err
}

func (s *Store) Get(id string) (Todo, bool, error) {
	var t Todo
	t.ID = id
	err := s.db.QueryRow(`SELECT title, done, created_at FROM todos WHERE id = $1`, id).Scan(&t.Title, &t.Done, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return Todo{}, false, nil
	}
	if err != nil {
		return Todo{}, false, err
	}
	return t, true, nil
}

func (s *Store) Update(id, title string, done bool) (Todo, bool, error) {
	t := Todo{ID: id, Title: title, Done: done}
	err := s.db.QueryRow(
		`UPDATE todos SET title = $1, done = $2 WHERE id = $3 RETURNING created_at`,
		title, done, id,
	).Scan(&t.CreatedAt)
	if err == sql.ErrNoRows {
		return Todo{}, false, nil
	}
	if err != nil {
		return Todo{}, false, err
	}
	return t, true, nil
}

func (s *Store) Delete(id string) (bool, error) {
	return s.DeleteContext(context.Background(), id)
}

// DeleteContext treats an already absent row as a successful replay.
func (s *Store) DeleteContext(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM todos WHERE id = $1`, id)
	if err != nil {
		return false, fmt.Errorf("delete todo: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count deleted todos: %w", err)
	}
	return n > 0, nil
}

type Position struct {
	CreatedAt time.Time
	ID        string
}

type PageRequest struct {
	Limit int
	Done  *bool
	After *Position
}

// ListPage reads one extra row to distinguish a full final page from a
// page with a continuation. The caller validates Limit before querying.
func (s *Store) ListPage(ctx context.Context, req PageRequest) ([]Todo, *Position, error) {
	if req.Limit < 1 {
		return nil, nil, fmt.Errorf("query todo page: limit must be positive")
	}
	const filtered = `SELECT id, title, done, created_at FROM todos
		WHERE ($1::boolean IS NULL OR done = $1)`
	const ordered = ` ORDER BY created_at, id LIMIT $2`
	var rows *sql.Rows
	var err error
	if after := req.After; after != nil {
		rows, err = s.db.QueryContext(ctx, filtered+` AND (created_at, id) > ($3, $4)`+ordered,
			req.Done, req.Limit+1, after.CreatedAt, after.ID)
	} else {
		rows, err = s.db.QueryContext(ctx, filtered+ordered, req.Done, req.Limit+1)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("query todo page: %w", err)
	}
	todos, err := scanTodos(rows)
	if err != nil {
		return nil, nil, fmt.Errorf("read todo page: %w", err)
	}
	if len(todos) <= req.Limit {
		return todos, nil, nil
	}
	last := todos[req.Limit-1]
	return todos[:req.Limit], &Position{CreatedAt: last.CreatedAt, ID: last.ID}, nil
}
