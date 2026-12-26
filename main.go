package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"todo-service/cache"
	"todo-service/event"
	"todo-service/pgstore"
)

// A nil value means omitted. Explicit null sets a pointer to the empty date.
type patchDate struct{ value *string }

func (d *patchDate) UnmarshalJSON(data []byte) error {
	var date *event.Date
	if err := json.Unmarshal(data, &date); err != nil {
		return err
	}
	value := ""
	if date != nil {
		value = string(*date)
	}
	d.value = &value
	return nil
}

type todoPatch struct {
	Title   *string   `json:"title"`
	Done    *bool     `json:"done"`
	DueDate patchDate `json:"due_date"`
}

func (p todoPatch) empty() bool {
	return p.Title == nil && p.Done == nil && p.DueDate.value == nil
}

type Todo struct {
	DueDate string `json:"due_date,omitempty"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Done    bool   `json:"done"`
}

type Store struct {
	now   func() time.Time
	mu    sync.RWMutex
	todos []Todo
}

func NewStore() *Store {
	return &Store{now: time.Now, todos: []Todo{}}
}

func (s *Store) List() []Todo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Todo, len(s.todos))
	copy(out, s.todos)
	return out
}

func (s *Store) FilterDone(done bool) []Todo {
	return s.filter(&done, nil)
}

func (s *Store) filter(done, overdue *bool) []Todo {
	today := ""
	if overdue != nil {
		today = s.now().UTC().Format(time.DateOnly)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Todo, 0)
	for _, todo := range s.todos {
		if done != nil && todo.Done != *done {
			continue
		}
		// Validated, zero-padded dates sort chronologically.
		late := !todo.Done && todo.DueDate != "" && todo.DueDate < today
		if overdue == nil || late == *overdue {
			out = append(out, todo)
		}
	}
	return out
}

// AddWithID inserts a todo under an id the caller already generated (see
// newTodoID), rather than assigning one here, so the same id can be used
// both for this immediate in-memory response and for the Kafka event a
// worker later writes into Postgres under.
func (s *Store) AddWithID(id, title string) Todo {
	return s.add(Todo{ID: id, Title: title})
}
func (s *Store) add(t Todo) Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.todos = append(s.todos, t)
	return t
}

func (s *Store) Get(id string) (Todo, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.todos {
		if t.ID == id {
			return t, true
		}
	}
	return Todo{}, false
}

func (s *Store) Update(id string, title string, done bool) (Todo, bool) {
	return s.patch(id, &title, &done, nil)
}

func (s *Store) Patch(id string, title *string, done *bool) (Todo, bool) {
	return s.patch(id, title, done, nil)
}

func (s *Store) patch(id string, title *string, done *bool, dueDate *string) (Todo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.todos {
		if t.ID == id {
			if title != nil {
				t.Title = *title
			}
			if done != nil {
				t.Done = *done
			}
			if dueDate != nil {
				t.DueDate = *dueDate
			}
			s.todos[i] = t
			return t, true
		}
	}
	return Todo{}, false
}

func (s *Store) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.todos {
		if t.ID == id {
			s.todos = append(s.todos[:i], s.todos[i+1:]...)
			return true
		}
	}
	return false
}

// titleIsWhitespaceOnly rejects titles with no non-whitespace characters
// without altering titles that contain visible characters.
func titleIsWhitespaceOnly(title string) bool {
	return strings.TrimSpace(title) == ""
}

const (
	maxBodyBytes  = 1 << 20
	maxTitleRunes = 500
)

// titleInvalid reports a title that is blank or longer than maxTitleRunes.
func titleInvalid(title string) bool {
	return titleIsWhitespaceOnly(title) || utf8.RuneCountInString(title) > maxTitleRunes
}

// decodeBody reads at most maxBodyBytes of r.Body and decodes it as JSON
// into dst. On failure it writes 413 (too large) or 400 (malformed) and
// returns false, so the caller only has to return.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return false
	}
	if json.Unmarshal(raw, dst) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

// DurablePager reads fresh pages directly from Postgres.
type DurablePager interface {
	ListPage(context.Context, pgstore.PageRequest) ([]pgstore.Todo, *pgstore.Position, error)
}

// DurableLister supplies the complete list used for stats.
type DurableLister interface {
	List() ([]pgstore.Todo, error)
}

// server holds the dependencies the handlers use, built once in main.
// durable is nil unless TODO_DATABASE_URL is set, so a run without Postgres
// still serves the other endpoints.
type server struct {
	todos       *Store
	durable     DurableLister
	pager       DurablePager
	idempotency IdempotencyStore
	publisher   EventPublisher
}

func boolFilter(values []string) (*bool, bool) {
	if values == nil {
		return nil, true
	}
	if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
		return nil, false
	}
	value := values[0] == "true"
	return &value, true
}

// parseLimit reads a limit query parameter: absent is (0, true), meaning no
// limit; exactly one positive integer is (n, true); anything else is invalid.
func parseLimit(values []string) (int, bool) {
	if values == nil {
		return 0, true
	}
	if len(values) != 1 {
		return 0, false
	}
	limit, err := strconv.Atoi(values[0])
	if err != nil || limit <= 0 {
		return 0, false
	}
	return limit, true
}

func (s *server) handleTodoCollection(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	done, validDone := boolFilter(q["done"])
	overdue, validOverdue := boolFilter(q["overdue"])
	if !validDone || !validOverdue {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	limit, validLimit := parseLimit(q["limit"])
	if !validLimit {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	todos := s.todos.filter(done, overdue)
	if limit > 0 && limit < len(todos) {
		todos = todos[:limit]
	}
	jsonNewline(todos, w)
}

func (s *server) handleTodos(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/todos")
	if path != "" {
		path = strings.TrimPrefix(path, "/")
	}

	switch r.Method {
	case http.MethodGet:
		if path == "" || path == "/" {
			s.handleTodoCollection(w, r)
			return
		}
		if t, ok := s.todos.Get(path); ok {
			jsonNewline(t, w)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return

	case http.MethodPost:
		s.createTodo(w, r)

	case http.MethodPut:
		s.replaceTodo(w, r, path)
		return

	case http.MethodPatch:
		s.patchTodo(w, r, path)
		return

	case http.MethodDelete:
		if path == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.handleDelete(w, r, path)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// createTodo handles POST /todos.
func (s *server) createTodo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title   string
		DueDate event.Date `json:"due_date"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if titleInvalid(body.Title) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	// Publishing and key state both outlive a client disconnect: a
	// publish cancelled after the broker already took the event would
	// release the key and let the retry publish it again, and a
	// cancelled Complete would leave the claim looking in flight.
	// publishTimeout keeps the publish inside the key's claim TTL.
	keyCtx := context.WithoutCancel(r.Context())
	if len(key) > maxIdempotencyKeyLen {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if key != "" {
		prior, err := s.idempotency.Claim(r.Context(), key, idempotencyRecord{Title: body.Title, DueDate: string(body.DueDate)})
		if err != nil {
			// Without the lookup there is no way to tell a retry from
			// a new request, so refuse rather than risk a duplicate.
			log.Printf("claim idempotency key: %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case prior == nil:
			// Claimed: fall through and create the todo.
		case !prior.sameRequest(body.Title, string(body.DueDate)):
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		case prior.Todo == nil:
			w.WriteHeader(http.StatusConflict)
			return
		default:
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(http.StatusCreated)
			jsonNewline(*prior.Todo, w)
			return
		}
	}

	// Publish first, cache second: the in-memory Store below is only
	// this process's own read cache for an immediate response --
	// Postgres, materialized by cmd/consumer off this same event, is
	// the durable store. A publish failure must not report success
	// with nothing behind it, so the store is only updated once the
	// event is confirmed queued.
	id := newTodoID()
	publishCtx, cancel := context.WithTimeout(keyCtx, publishTimeout)
	err := s.publisher.Publish(publishCtx, event.TodoCreated{ID: id, Title: body.Title, CreatedAt: time.Now().UTC(), DueDate: body.DueDate})
	cancel()
	if err != nil {
		log.Printf("publish todo.created for %s: %v", id, err)
		if key != "" {
			// Nothing was created, so the client's retry must be
			// allowed to try again under the same key.
			if err := s.idempotency.Release(keyCtx, key); err != nil {
				log.Printf("release idempotency key: %v", err)
			}
		}
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	t := s.todos.add(Todo{ID: id, Title: body.Title, DueDate: string(body.DueDate)})
	if key != "" {
		// The event is already published, so a failure here is logged,
		// not returned: an error response would invite the very retry
		// this key exists to absorb.
		if err := s.idempotency.Complete(keyCtx, key, idempotencyRecord{Title: body.Title, DueDate: string(body.DueDate), Todo: &t}); err != nil {
			log.Printf("complete idempotency key for %s: %v", id, err)
		}
	}
	w.WriteHeader(http.StatusCreated)
	jsonNewline(t, w)
}

// replaceTodo handles PUT /todos/{id}.
func (s *server) replaceTodo(w http.ResponseWriter, r *http.Request, path string) {
	if path == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var body struct {
		Title   string     `json:"title"`
		Done    bool       `json:"done"`
		DueDate event.Date `json:"due_date"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if titleInvalid(body.Title) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	date := string(body.DueDate)
	if t, ok := s.todos.patch(path, &body.Title, &body.Done, &date); ok {
		jsonNewline(t, w)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

// patchTodo handles PATCH /todos/{id}.
func (s *server) patchTodo(w http.ResponseWriter, r *http.Request, path string) {
	if path == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var body todoPatch
	if !decodeBody(w, r, &body) {
		return
	}
	if body.empty() {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if body.Title != nil && titleInvalid(*body.Title) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if t, ok := s.todos.patch(path, body.Title, body.Done, body.DueDate.value); ok {
		jsonNewline(t, w)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

type durableStats struct {
	Total int `json:"total"`
	Done  int `json:"done"`
}

type todoSummary struct {
	Total int `json:"total"`
	Done  int `json:"done"`
	Open  int `json:"open"`
}

func (s *server) handleTodosSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	todos := s.todos.List()
	summary := todoSummary{Total: len(todos)}
	for _, todo := range todos {
		if todo.Done {
			summary.Done++
		}
	}
	summary.Open = summary.Total - summary.Done
	jsonNewline(summary, w)
}

func readDurable(w http.ResponseWriter, store DurableLister) ([]pgstore.Todo, bool) {
	if store == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil, false
	}
	todos, err := store.List()
	if err != nil {
		log.Printf("list durable todos: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return nil, false
	}
	return todos, true
}

func (s *server) handleTodosDurable(w http.ResponseWriter, r *http.Request) {
	serveDurable(w, r, s.pager)
}

const maxCursorLength = 8 << 10

func encodeCursor(pos pgstore.Position) string {
	if pos.ID == "" || len(pos.ID) > maxCursorLength || !utf8.ValidString(pos.ID) || strings.ContainsRune(pos.ID, 0) {
		return ""
	}
	stamp, err := pos.CreatedAt.UTC().MarshalText()
	if err != nil || base64.RawURLEncoding.EncodedLen(len(stamp)+1+len(pos.ID)) > maxCursorLength {
		return ""
	}
	raw := string(stamp) + "\n" + pos.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func parseCursor(values []string) (*pgstore.Position, bool) {
	if values == nil {
		return nil, true
	}
	if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > maxCursorLength {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(values[0])
	if err != nil {
		return nil, false
	}
	stamp, id, _ := strings.Cut(string(raw), "\n")
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return nil, false
	}
	pos := pgstore.Position{CreatedAt: at, ID: id}
	return &pos, encodeCursor(pos) == values[0]
}

func durablePageRequest(raw string) (pgstore.PageRequest, string) {
	var req pgstore.PageRequest
	q, err := url.ParseQuery(raw)
	if err != nil {
		for field := range strings.SplitSeq(raw, "&") {
			if _, err := url.ParseQuery(field); err != nil {
				key, _, _ := strings.Cut(field, "=")
				name, err := url.QueryUnescape(key)
				if err == nil && (name == "done" || name == "limit" || name == "after") {
					return req, name + " has invalid encoding"
				}
			}
		}
		return req, "invalid query encoding"
	}
	done, valid := boolFilter(q["done"])
	if !valid {
		return req, "done must be true or false"
	}
	limit, valid := parseLimit(q["limit"])
	if !valid || limit > 100 {
		return req, "limit must be a positive integer up to 100"
	}
	if limit == 0 {
		limit = 100
	}
	after, valid := parseCursor(q["after"])
	if !valid {
		return req, "after must be a valid cursor"
	}
	return pgstore.PageRequest{Limit: limit, Done: done, After: after}, ""
}

func serveDurable(w http.ResponseWriter, r *http.Request, store DurablePager) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	req, msg := durablePageRequest(r.URL.RawQuery)
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	if store == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
	defer cancel()
	todos, next, err := store.ListPage(ctx, req)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		log.Printf("read durable page failed (status %d)", status)
		w.WriteHeader(status)
		return
	}
	if next != nil {
		cursor := encodeCursor(*next)
		if cursor == "" {
			log.Print("unusable durable page position")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Next-Cursor", cursor)
	}
	jsonNewline(todos, w)
}

func (s *server) handleTodosDurableStats(w http.ResponseWriter, r *http.Request) {
	// Reject the method before looking at the durable store: even an unavailable
	// store must not turn a non-GET into a durable read.
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	todos, ok := readDurable(w, s.durable)
	if !ok {
		return
	}
	stats := durableStats{Total: len(todos)}
	for _, todo := range todos {
		if todo.Done {
			stats.Done++
		}
	}
	jsonNewline(stats, w)
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	jsonNewline(struct {
		Status string `json:"status"`
	}{Status: "ok"}, w)
}

func (s *server) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", handleHealthz)
	mux.HandleFunc("/todos", s.handleTodos)
	mux.HandleFunc("/todos/", s.handleTodos)
	mux.HandleFunc("/todos/summary", s.handleTodosSummary)
	mux.HandleFunc("/todos/durable", s.handleTodosDurable)
	mux.HandleFunc("/todos/durable/stats", s.handleTodosDurableStats)
}

func jsonNewline(v any, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// publishTimeout caps one todo.created publish. It must stay well under
// idempotencyClaimTTL: a publish still running when its claim expires
// lets a retry claim the key and publish a second todo.
const publishTimeout = 10 * time.Second

// Stats can reuse the full list until invalidation or expiry.
const durableListCacheTTL = 30 * time.Second

func main() {
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		log.Fatal("REDIS_ADDR is required (e.g. localhost:6380)")
	}
	rdb, err := cache.Connect(redisAddr)
	if err != nil {
		log.Fatalf("connect to redis: %v", err)
	}
	clients := []io.Closer{rdb}
	srv := &server{todos: NewStore(), idempotency: redisIdempotencyStore{rdb: rdb}, publisher: noopPublisher{}}
	log.Printf("redis connected at %s", redisAddr)

	// The publisher stays noopPublisher (see publisher.go) unless
	// KAFKA_BROKERS is set -- so running this binary with no Kafka
	// configured behaves exactly as it did before Kafka was added.
	if brokers := os.Getenv("KAFKA_BROKERS"); brokers != "" {
		kp := NewKafkaPublisher(strings.Split(brokers, ","), os.Getenv("KAFKA_TOPIC"))
		clients = append(clients, kp)
		srv.publisher = kp
		log.Print("publishing to Kafka create and delete topics")
	}

	// srv.durable stays nil (see DurableLister above) unless
	// TODO_DATABASE_URL is set -- a missing or unreachable Postgres must
	// not prevent the API from serving its existing endpoints, so a
	// connect failure only logs and continues, mirroring how the Kafka
	// wiring above simply does nothing when KAFKA_BROKERS is unset.
	if dsn := os.Getenv("TODO_DATABASE_URL"); dsn != "" {
		ds, err := pgstore.New(dsn)
		if err != nil {
			log.Printf("connect durable store: %v -- /todos/durable will be unavailable", err)
		} else {
			clients = append(clients, ds)
			srv.pager = ds
			srv.durable = cache.NewListCache(rdb, ds, durableListCacheTTL)
			log.Printf("durable store connected, stats list cached in Redis for %s", durableListCacheTTL)
		}
	}

	srv.registerRoutes(http.DefaultServeMux)
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	ln, err := new(net.ListenConfig).Listen(context.Background(), "tcp", ":"+port)
	if err != nil {
		log.Fatalf("listen on :%s: %v", port, err)
	}
	ctx := stopContext()
	fmt.Printf("listening on :%s\n", port)
	limits := stopLimits{drain: drainLimit, close: closeLimit}
	if err := serveUntilStopped(ctx, newHTTPServer(http.DefaultServeMux), ln, limits, clients); err != nil {
		log.Fatalf("serve API: %v", err)
	}
}

func (s *server) handleDelete(w http.ResponseWriter, r *http.Request, id string) {
	d := deleteService{todos: s.todos, publisher: s.publisher}
	found, err := d.delete(r.Context(), id)
	switch {
	case err != nil:
		log.Printf("delete todo: %v", err)
		w.WriteHeader(http.StatusBadGateway)
	case !found:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
