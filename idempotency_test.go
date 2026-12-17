package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"todo-service/event"
)

// fakeIdempotency is an IdempotencyStore for unit tests -- no live Redis.
// The real Redis-backed store is exercised by integration_test.go.
type fakeIdempotency struct {
	records  map[string]idempotencyRecord
	claimErr error
}

func (f *fakeIdempotency) Claim(_ context.Context, key string, rec idempotencyRecord) (*idempotencyRecord, error) {
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	if rec, ok := f.records[key]; ok {
		return &rec, nil
	}
	f.records[key] = rec
	return nil, nil
}

func (f *fakeIdempotency) Complete(ctx context.Context, key string, rec idempotencyRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.records[key] = rec
	return nil
}

func (f *fakeIdempotency) Release(_ context.Context, key string) error {
	delete(f.records, key)
	return nil
}

// countingPublisher records every event it's asked to publish, failing
// with err when set.
type countingPublisher struct {
	noopPublisher
	published []event.TodoCreated
	err       error
}

func (p *countingPublisher) Publish(_ context.Context, evt event.TodoCreated) error {
	if p.err != nil {
		return p.err
	}
	p.published = append(p.published, evt)
	return nil
}

func withIdempotencyFakes(t *testing.T) (*server, *fakeIdempotency, *countingPublisher) {
	t.Helper()
	fake, pub := &fakeIdempotency{records: map[string]idempotencyRecord{}}, &countingPublisher{}
	s := newTestServer()
	s.idempotency, s.publisher = fake, pub
	return s, fake, pub
}

func postWithKey(s *server, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/todos", bytes.NewBufferString(body))
	req.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	s.handleTodos(w, req)
	return w
}

func TestIdempotentPostReplaysWithoutRepublishing(t *testing.T) {
	s, _, pub := withIdempotencyFakes(t)

	first := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first POST expected 201, got %d", first.Code)
	}
	var created Todo
	json.NewDecoder(first.Body).Decode(&created)

	retry := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if retry.Code != http.StatusCreated {
		t.Fatalf("retry expected 201, got %d", retry.Code)
	}
	if retry.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatal("retry should be marked Idempotent-Replayed")
	}
	var replayed Todo
	json.NewDecoder(retry.Body).Decode(&replayed)
	if replayed != created {
		t.Fatalf("retry returned %+v, want the original %+v", replayed, created)
	}
	if len(pub.published) != 1 {
		t.Fatalf("expected exactly 1 todo.created event, got %d", len(pub.published))
	}
	if len(s.todos.List()) != 1 {
		t.Fatalf("expected 1 todo in the store, got %d", len(s.todos.List()))
	}
}

func TestIdempotentPostDistinctKeysCreateDistinctTodos(t *testing.T) {
	s, _, pub := withIdempotencyFakes(t)

	postWithKey(s, "k1", `{"title":"same"}`)
	postWithKey(s, "k2", `{"title":"same"}`)
	if len(pub.published) != 2 {
		t.Fatalf("expected 2 events for 2 keys, got %d", len(pub.published))
	}
}

func TestIdempotentPostKeyReusedForDifferentTitle(t *testing.T) {
	s, _, pub := withIdempotencyFakes(t)

	postWithKey(s, "k1", `{"title":"first"}`)
	w := postWithKey(s, "k1", `{"title":"second"}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", w.Code)
	}
	if len(pub.published) != 1 {
		t.Fatalf("expected no second event, got %d events", len(pub.published))
	}
}

func TestIdempotentPostKeyReuseComparesDueDate(t *testing.T) {
	const (
		jan   = `{"title":"a","due_date":"2026-01-01"}`
		feb   = `{"title":"a","due_date":"2026-02-02"}`
		undue = `{"title":"a"}`
	)
	tests := []struct {
		name         string
		first        string
		pending      *idempotencyRecord // set instead of posting first
		second       string
		wantCode     int
		wantReplayed bool
		wantEvents   int
	}{
		{name: "different due date", first: jan, second: feb, wantCode: 422, wantEvents: 1},
		{name: "same due date replays", first: jan, second: jan, wantCode: 201, wantReplayed: true, wantEvents: 1},
		{name: "no due date on both replays", first: undue, second: undue, wantCode: 201, wantReplayed: true, wantEvents: 1},
		{name: "due date dropped", first: jan, second: undue, wantCode: 422, wantEvents: 1},
		{name: "due date added", first: undue, second: jan, wantCode: 422, wantEvents: 1},
		{name: "in flight with different due date", pending: &idempotencyRecord{Title: "a", DueDate: "2026-01-01"}, second: feb, wantCode: 422},
		{
			name:         "record stored before due date was recorded",
			pending:      &idempotencyRecord{Title: "a", Todo: &Todo{ID: "x", Title: "a", DueDate: "2026-01-01"}},
			second:       jan,
			wantCode:     201,
			wantReplayed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, fake, pub := withIdempotencyFakes(t)
			if tt.pending != nil {
				fake.records["k1"] = *tt.pending
			} else {
				postWithKey(s, "k1", tt.first)
			}
			w := postWithKey(s, "k1", tt.second)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d", w.Code, tt.wantCode)
			}
			if got := w.Header().Get("Idempotent-Replayed") == "true"; got != tt.wantReplayed {
				t.Fatalf("replayed = %v, want %v", got, tt.wantReplayed)
			}
			if len(pub.published) != tt.wantEvents {
				t.Fatalf("events = %d, want %d", len(pub.published), tt.wantEvents)
			}
		})
	}
}

func TestIdempotentPostWhileFirstRequestInFlight(t *testing.T) {
	s, fake, pub := withIdempotencyFakes(t)
	fake.records["k1"] = idempotencyRecord{Title: "buy milk"} // claimed, not completed

	w := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", w.Code)
	}
	if len(pub.published) != 0 {
		t.Fatalf("expected no event, got %d", len(pub.published))
	}
}

func TestIdempotentPostPublishFailureReleasesKey(t *testing.T) {
	s, fake, pub := withIdempotencyFakes(t)
	pub.err = errors.New("broker down")

	w := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", w.Code)
	}
	if _, held := fake.records["k1"]; held {
		t.Fatal("a failed publish must release the key")
	}

	pub.err = nil
	retry := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if retry.Code != http.StatusCreated || retry.Header().Get("Idempotent-Replayed") != "" {
		t.Fatalf("retry after a failed publish should create fresh: code %d, replayed %q", retry.Code, retry.Header().Get("Idempotent-Replayed"))
	}
	if len(pub.published) != 1 {
		t.Fatalf("expected 1 event after the retry, got %d", len(pub.published))
	}
}

func TestIdempotentPostStoreUnavailable(t *testing.T) {
	s, fake, pub := withIdempotencyFakes(t)
	fake.claimErr = errors.New("redis down")

	w := postWithKey(s, "k1", `{"title":"buy milk"}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if len(pub.published) != 0 {
		t.Fatalf("expected no event, got %d", len(pub.published))
	}
}

func TestIdempotentPostKeyTooLong(t *testing.T) {
	s, _, pub := withIdempotencyFakes(t)

	w := postWithKey(s, strings.Repeat("k", maxIdempotencyKeyLen+1), `{"title":"buy milk"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	if len(pub.published) != 0 {
		t.Fatalf("expected no event, got %d", len(pub.published))
	}
}

// TestPostStampsCreatedAt: the event carries the API's own creation time,
// which the consumer stores as created_at -- without it the consumer falls
// back to its insert time and a backlog reorders the durable list.
func TestPostStampsCreatedAt(t *testing.T) {
	s, _, pub := withIdempotencyFakes(t)
	before := time.Now()
	handler(s, "", "POST", `{"title":"buy milk"}`)
	after := time.Now()

	if len(pub.published) != 1 {
		t.Fatalf("expected 1 event, got %d", len(pub.published))
	}
	if at := pub.published[0].CreatedAt; at.Before(before) || at.After(after) {
		t.Fatalf("event CreatedAt = %v, want between %v and %v", at, before, after)
	}
}

func TestPublishTimeoutFitsInsideClaimTTL(t *testing.T) {
	if publishTimeout*2 > idempotencyClaimTTL {
		t.Fatalf("publishTimeout %v must be well under idempotencyClaimTTL %v", publishTimeout, idempotencyClaimTTL)
	}
}

// cancelAwarePublisher fails like kafka-go does when its context is
// cancelled mid-write.
type cancelAwarePublisher struct{ countingPublisher }

func (p *cancelAwarePublisher) Publish(ctx context.Context, evt event.TodoCreated) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.countingPublisher.Publish(ctx, evt)
}

// TestIdempotentPostPublishOutlivesClientDisconnect: a client that has
// already gone must not cancel the publish, or the handler would release
// the key for an event the broker may already hold.
func TestIdempotentPostPublishOutlivesClientDisconnect(t *testing.T) {
	s, fake, _ := withIdempotencyFakes(t)
	pub := &cancelAwarePublisher{}
	s.publisher = pub
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := httptest.NewRequest(http.MethodPost, "/todos", bytes.NewBufferString(`{"title":"buy milk"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "k1")
	s.handleTodos(httptest.NewRecorder(), req)

	if len(pub.published) != 1 {
		t.Fatalf("expected the publish to go through, got %d events", len(pub.published))
	}
	if rec, ok := fake.records["k1"]; !ok || rec.Todo == nil {
		t.Fatalf("key should hold the completed todo, got %+v (present=%v)", rec, ok)
	}
}

func TestPostWithoutKeyNeverTouchesIdempotencyStore(t *testing.T) {
	s, fake, _ := withIdempotencyFakes(t)
	fake.claimErr = errors.New("must not be called")

	w := handler(s, "", "POST", `{"title":"buy milk"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Code)
	}
}

// TestIdempotentPostCompletesAfterClientDisconnect: the client's context is
// cancelled by the time the todo is recorded under its key. The record must
// still be written, or a later retry would publish a duplicate.
func TestIdempotentPostCompletesAfterClientDisconnect(t *testing.T) {
	s, fake, _ := withIdempotencyFakes(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := httptest.NewRequest(http.MethodPost, "/todos", bytes.NewBufferString(`{"title":"buy milk"}`)).WithContext(ctx)
	req.Header.Set("Idempotency-Key", "k1")
	s.handleTodos(httptest.NewRecorder(), req)

	if rec, ok := fake.records["k1"]; !ok || rec.Todo == nil {
		t.Fatalf("key should hold the completed todo, got %+v (present=%v)", rec, ok)
	}
}
