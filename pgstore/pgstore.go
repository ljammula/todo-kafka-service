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
	DueDate   string    `json:"due_date,omitempty"` // YYYY-MM-DD; "" means none
}

// dueDateColumn uses to_char because the driver returns a DATE as a timestamp.
const dueDateColumn = `COALESCE(to_char(due_date, 'YYYY-MM-DD'), '')`

// todoColumns is what scanTodos reads.
const todoColumns = `id, title, done, created_at, ` + dueDateColumn

// Store is a connection pool against one Postgres database whose schema
// has already been migrated.
type Store struct {
	db *sql.DB
}

// maxOpenConns is the most connections one Store opens; callers past it wait.
const maxOpenConns = 20

// New opens a connection pool against dsn. Apply migrations separately with
// `make db-migrate up` before starting the service. dsn is a standard
// postgres:// connection string, e.g.
// "postgres://todo:todo@localhost:5433/todo?sslmode=disable".
func New(dsn string) (*Store, error) { return open(dsn, maxOpenConns) }

func open(dsn string, maxConns int) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(maxConns)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// List returns every todo, oldest first.
func (s *Store) List() ([]Todo, error) {
	rows, err := s.db.QueryContext(context.Background(), `SELECT `+todoColumns+` FROM todos ORDER BY created_at, id`)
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
		if err := rows.Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt, &t.DueDate); err != nil {
			return nil, fmt.Errorf("scan todo: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate todos: %w", err)
	}
	return out, nil
}

func (s *Store) AddWithID(id, title string, createdAt time.Time, dueDate string) error {
	return s.AddWithIDContext(context.Background(), id, title, createdAt, dueDate)
}

// AddWithIDContext inserts a todo under an id the caller already generated (the
// API generates it once, publishes it in the Kafka event, and this is the
// consumer writing the same id back) rather than letting Postgres assign
// one, so the id a client saw in the POST response is the same id that
// eventually lands durably. ON CONFLICT DO NOTHING makes this idempotent
// against Kafka's own at-least-once redelivery -- cmd/consumer relies on
// that to safely retry a message it isn't sure committed. A zero createdAt
// means "unknown" and records the insert time instead; an empty dueDate means
// none. An id whose delete was already applied (see DeleteContext) is not
// inserted.
func (s *Store) AddWithIDContext(ctx context.Context, id, title string, createdAt time.Time, dueDate string) error {
	at := sql.NullTime{Time: createdAt, Valid: !createdAt.IsZero()}
	due := sql.NullString{String: dueDate, Valid: dueDate != ""}
	err := s.inLockedTx(ctx, id, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO todos (id, title, done, created_at, due_date)
			SELECT $1, $2, false, COALESCE($3, now()), $4::date
			WHERE NOT EXISTS (SELECT 1 FROM deleted_todos WHERE id = $1)
			ON CONFLICT (id) DO NOTHING`,
			id, title, at, due,
		)
		return err
	})
	if err != nil {
		return fmt.Errorf("add todo: %w", err)
	}
	return nil
}

// inLockedTx runs fn in a transaction holding a per-id advisory lock, so the
// create and the delete of one id never interleave, whichever consumer
// applies them. The lock key is a 64-bit hash; a collision only adds waiting.
func (s *Store) inLockedTx(ctx context.Context, id string, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit; the original error is what matters
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, id); err != nil {
		return fmt.Errorf("lock todo id: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (s *Store) Get(id string) (Todo, bool, error) {
	var t Todo
	err := s.db.QueryRowContext(context.Background(), `SELECT `+todoColumns+` FROM todos WHERE id = $1`, id).
		Scan(&t.ID, &t.Title, &t.Done, &t.CreatedAt, &t.DueDate)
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
	err := s.db.QueryRowContext(context.Background(),
		`UPDATE todos SET title = $1, done = $2 WHERE id = $3 RETURNING created_at, `+dueDateColumn,
		title, done, id,
	).Scan(&t.CreatedAt, &t.DueDate)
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

// DeleteContext removes the todo and remembers the id in deleted_todos for
// good, so a create applied later or replayed cannot bring it back. An
// already absent row is a successful replay; the result says whether a row
// was removed.
func (s *Store) DeleteContext(ctx context.Context, id string) (bool, error) {
	var removed bool
	err := s.inLockedTx(ctx, id, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO deleted_todos (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, id); err != nil {
			return fmt.Errorf("record deleted todo: %w", err)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM todos WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("remove todo row: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("count deleted todos: %w", err)
		}
		removed = n > 0
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("delete todo: %w", err)
	}
	return removed, nil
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
	const filtered = `SELECT ` + todoColumns + ` FROM todos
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
