package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"

	"todo-service/event"
)

// fakeWorld is a message source and todo store that record every call in
// one ordered log, so tests can assert what happened in what order.
type fakeWorld struct {
	t         *testing.T
	deleteErr error
	absent    bool
	queue     []kafka.Message
	failures  map[string]int // todo ID -> remaining save failures
	log       []string
	commits   []string
	onFail    func()
	onFetch   func()
	onSave    func(context.Context) error
	commitErr error
}

func (w *fakeWorld) FetchMessage(context.Context) (kafka.Message, error) {
	if len(w.queue) == 0 {
		return kafka.Message{}, io.EOF
	}
	m := w.queue[0]
	w.queue = w.queue[1:]
	w.log = append(w.log, "fetch "+string(m.Key))
	if w.onFetch != nil {
		w.onFetch()
	}
	return m, nil
}

func (w *fakeWorld) CommitMessages(ctx context.Context, msgs ...kafka.Message) error {
	for _, m := range msgs {
		if w.t != nil {
			if string(m.Key) == "D" && (m.Topic != "team.deleted" || m.Offset != 42) {
				w.t.Error("committed wrong record")
			}
			checkDeadline(w.t, ctx, 5*time.Second)
		}
		w.log = append(w.log, "commit "+string(m.Key))
		w.commits = append(w.commits, string(m.Key))
	}
	return w.commitErr
}

func (w *fakeWorld) AddWithIDContext(ctx context.Context, id, _ string, _ time.Time, _ string) error {
	w.log = append(w.log, "store "+id)
	if w.onSave != nil {
		return w.onSave(ctx)
	}
	if w.failures[id] > 0 {
		w.failures[id]--
		if w.onFail != nil {
			w.onFail()
		}
		return errors.New("postgres down")
	}
	return nil
}

func todoMsg(t *testing.T, id string) kafka.Message {
	t.Helper()
	v, err := json.Marshal(event.TodoCreated{ID: id, Title: "t " + id})
	if err != nil {
		t.Fatal(err)
	}
	return kafka.Message{Topic: event.TodosCreatedTopic, Key: []byte(id), Value: v}
}

func newConsumer(w *fakeWorld, invalidations *int) *consumer {
	return &consumer{
		created: event.TodosCreatedTopic,
		deleted: event.TodosDeletedTopic,
		src:     w,
		store:   w,
		invalidate: func(context.Context) error {
			if invalidations != nil {
				*invalidations++
			}
			return nil
		},
		base: time.Microsecond,
		max:  time.Millisecond,
	}
}

// runToEOF runs c until the fake source's queue is empty.
func runToEOF(t *testing.T, c *consumer) {
	t.Helper()
	if err := c.Run(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("Run err = %v, want io.EOF from the empty source", err)
	}
}

func TestRunFailedSaveBlocksLaterMessages(t *testing.T) {
	w := &fakeWorld{failures: map[string]int{"A": 2}}
	w.queue = []kafka.Message{todoMsg(t, "A"), todoMsg(t, "B")}

	err := newConsumer(w, nil).Run(context.Background())
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Run err = %v, want io.EOF from the empty source", err)
	}
	want := []string{
		"fetch A", "store A", "store A", "store A", "commit A",
		"fetch B", "store B", "commit B",
	}
	if fmt.Sprint(w.log) != fmt.Sprint(want) {
		t.Fatalf("log = %v\nwant  %v", w.log, want)
	}
}

func TestRunSaveCallsAfterNFailures(t *testing.T) {
	for _, n := range []int{0, 1, 3} {
		t.Run(fmt.Sprintf("failures=%d", n), func(t *testing.T) {
			w := &fakeWorld{failures: map[string]int{"A": n}}
			w.queue = []kafka.Message{todoMsg(t, "A")}

			runToEOF(t, newConsumer(w, nil))

			stores := 0
			for _, e := range w.log {
				if e == "store A" {
					stores++
				}
			}
			if stores != n+1 {
				t.Errorf("store calls = %d, want %d", stores, n+1)
			}
			if len(w.commits) != 1 {
				t.Errorf("commits = %v, want exactly one", w.commits)
			}
		})
	}
}

func TestRunCancelledDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &fakeWorld{failures: map[string]int{"A": 1}, onFail: cancel}
	w.queue = []kafka.Message{todoMsg(t, "A")}
	c := newConsumer(w, nil)
	c.base, c.max = time.Hour, time.Hour

	err := c.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if len(w.commits) != 0 {
		t.Errorf("commits = %v, want none", w.commits)
	}
}

func TestRunStop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(w *fakeWorld, stop func())
		want  string
	}{
		{"save is retried", func(w *fakeWorld, stop func()) {
			attempts := 0
			w.onSave = func(context.Context) error {
				if attempts++; attempts == 2 {
					stop()
				}
				return errors.New("postgres down")
			}
		}, "[fetch A store A store A]"},
		{"save blocks until its context ends", func(w *fakeWorld, stop func()) {
			w.onSave = func(ctx context.Context) error {
				stop()
				select {
				case <-ctx.Done():
					// Like lib/pq, whose error does not wrap context.Canceled.
					return errors.New("canceling statement due to user request")
				case <-time.After(2 * time.Second):
					w.t.Error("the stop did not reach the save")
					return nil
				}
			}
		}, "[fetch A store A]"},
		{"message returned after the stop", func(w *fakeWorld, stop func()) {
			w.onFetch = stop
		}, "[fetch A]"},
		{"save succeeds as the stop comes", func(w *fakeWorld, stop func()) {
			w.onSave = func(context.Context) error {
				stop()
				return nil
			}
		}, "[fetch A store A invalidate commit A fetch B]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Go picks at random between an ended context and a due retry, so one run proves little.
			for range 100 {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				w := &fakeWorld{t: t, queue: []kafka.Message{todoMsg(t, "A"), todoMsg(t, "B")}}
				tc.setup(w, stop)
				c := newConsumer(w, nil)
				c.base, c.max = 0, 0
				c.invalidate = func(ctx context.Context) error {
					w.log = append(w.log, "invalidate")
					if ctx.Err() != nil {
						t.Error("invalidate got an ended context")
					}
					return nil
				}
				if err := c.Run(ctx); !errors.Is(err, context.Canceled) || fmt.Sprint(w.log) != tc.want {
					t.Fatalf("got %v, %v want %s, %v", w.log, err, tc.want, context.Canceled)
				}
			}
		})
	}
}

func TestRunSkipsMalformedMessage(t *testing.T) {
	w := &fakeWorld{}
	w.queue = []kafka.Message{{Topic: event.TodosCreatedTopic, Key: []byte("bad"), Value: []byte("{not json")}, todoMsg(t, "A")}

	runToEOF(t, newConsumer(w, nil))

	if fmt.Sprint(w.commits) != "[bad A]" {
		t.Errorf("commits = %v, want [bad A]", w.commits)
	}
	for _, e := range w.log {
		if e == "store " {
			t.Errorf("store called for malformed message: %v", w.log)
		}
	}
}

func TestRunSkipsInvalidEvent(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"empty object", `{}`},
		{"null", `null`},
		{"empty id", `{"title":"x"}`},
		{"blank title", `{"id":"bad","title":"  "}`},
		{"due date not a leap year", `{"id":"bad","title":"x","due_date":"2026-02-29"}`},
		{"due date unpadded month", `{"id":"bad","title":"x","due_date":"2026-1-01"}`},
		{"due date empty", `{"id":"bad","title":"x","due_date":""}`},
		{"due date number", `{"id":"bad","title":"x","due_date":42}`},
		{"due date null", `{"id":"bad","title":"x","due_date":null}`},
		{"due date year zero", `{"id":"bad","title":"x","due_date":"0000-01-01"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &fakeWorld{}
			w.queue = []kafka.Message{{Topic: event.TodosCreatedTopic, Key: []byte("bad"), Value: []byte(tc.raw)}, todoMsg(t, "B")}
			var invalidations int

			runToEOF(t, newConsumer(w, &invalidations))

			if fmt.Sprint(w.commits) != "[bad B]" {
				t.Errorf("commits = %v, want [bad B]", w.commits)
			}
			if got := fmt.Sprint(w.log); got != "[fetch bad commit bad fetch B store B commit B]" {
				t.Errorf("log = %v, want only B stored", w.log)
			}
			if invalidations != 1 {
				t.Errorf("invalidations = %d, want 1 (valid event only)", invalidations)
			}
		})
	}
}

func TestRunInvalidatesOnceAfterSave(t *testing.T) {
	w := &fakeWorld{failures: map[string]int{"A": 2}}
	w.queue = []kafka.Message{todoMsg(t, "A")}
	n := 0

	runToEOF(t, newConsumer(w, &n))

	if n != 1 {
		t.Errorf("invalidate calls = %d, want 1", n)
	}
}

func TestRunContinuesAfterInvalidateAndCommitErrors(t *testing.T) {
	w := &fakeWorld{commitErr: errors.New("commit failed")}
	w.queue = []kafka.Message{todoMsg(t, "A"), todoMsg(t, "B")}
	c := newConsumer(w, nil)
	c.invalidate = func(context.Context) error { return errors.New("redis down") }

	runToEOF(t, c)

	if fmt.Sprint(w.commits) != "[A B]" {
		t.Errorf("commits = %v, want [A B]", w.commits)
	}
}

type failingSource struct{ err error }

func (f failingSource) FetchMessage(context.Context) (kafka.Message, error) {
	return kafka.Message{}, f.err
}
func (f failingSource) CommitMessages(context.Context, ...kafka.Message) error { return nil }

func TestRunFetchErrorIsWrapped(t *testing.T) {
	boom := errors.New("broker gone")
	c := &consumer{src: failingSource{boom}}

	if err := c.Run(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Run err = %v, want it to wrap %v", err, boom)
	}
}

func TestBackoffDelay(t *testing.T) {
	base, max := 500*time.Millisecond, 10*time.Second
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{0, 500 * time.Millisecond},
		{1, time.Second},
		{2, 2 * time.Second},
		{4, 8 * time.Second},
		{5, max},
		{6, max},
		{1000, max},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.attempt), func(t *testing.T) {
			if got := backoffDelay(tc.attempt, base, max); got != tc.want {
				t.Errorf("backoffDelay(%d) = %v, want %v", tc.attempt, got, tc.want)
			}
		})
	}
}

func checkDeadline(t *testing.T, ctx context.Context, limit time.Duration) {
	t.Helper()
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > limit || ctx.Err() != nil {
		t.Errorf("want live context capped at %s, got %v", limit, ctx)
	}
}

func (w *fakeWorld) DeleteContext(ctx context.Context, id string) (bool, error) {
	checkDeadline(w.t, ctx, 2*time.Second)
	w.log = append(w.log, "delete "+id)
	if err := w.deleteErr; err != nil {
		w.deleteErr = nil
		if w.onFail != nil {
			w.onFail()
		}
		return false, err
	}
	return !w.absent, nil
}

func TestRunDelete(t *testing.T) {
	const valid = `{"id":"A","deleted_at":"2025-01-01T00:00:00Z"}`
	const done = " invalidate commit D fetch B store B invalidate commit B]"
	const skip = "[fetch D commit D fetch B store B invalidate commit B]"
	for _, tc := range []struct {
		name, body                string
		fail                      error
		absent, cancel, cacheFail bool
		commitErr                 error
		want                      string
	}{
		{name: "present", body: valid, want: "[fetch D delete A" + done},
		{name: "absent", body: valid, absent: true, want: "[fetch D delete A" + done},
		{name: "retry", body: valid, fail: errors.New("SQL"), want: "[fetch D delete A delete A" + done},
		{name: "timeout", body: valid, fail: context.DeadlineExceeded, want: "[fetch D delete A delete A" + done},
		{name: "cancel", body: valid, fail: errors.New("SQL"), cancel: true, want: "[fetch D delete A]"},
		{name: "cache and commit", body: valid, cacheFail: true, commitErr: errors.New("broker"), want: "[fetch D delete A" + done},
		{name: "commit timeout", body: valid, commitErr: context.DeadlineExceeded, want: "[fetch D delete A" + done},
		{name: "malformed", body: "{", want: skip},
		{name: "invalid time", body: `{"id":"A","deleted_at":"bad"}`, want: skip},
		{name: "missing time", body: `{"id":"A","title":"wrong topic"}`, want: skip},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			create := todoMsg(t, "B")
			create.Topic = "team"
			w := &fakeWorld{t: t, absent: tc.absent, deleteErr: tc.fail, commitErr: tc.commitErr}
			w.queue = []kafka.Message{{Topic: "team.deleted", Offset: 42, Key: []byte("D"), Value: []byte(tc.body)}, create}
			c := newConsumer(w, nil)
			c.created, c.deleted = event.Topics("team")
			c.invalidate = func(context.Context) error {
				w.log = append(w.log, "invalidate")
				if tc.cacheFail {
					return errors.New("cache")
				}
				return nil
			}
			wantErr := io.EOF
			if tc.cancel {
				w.onFail = cancel
				c.base, c.max = time.Hour, time.Hour
				wantErr = context.Canceled
			}
			if err := c.Run(ctx); !errors.Is(err, wantErr) || fmt.Sprint(w.log) != tc.want {
				t.Fatalf("got %v, %v want %s, %v", w.log, err, tc.want, wantErr)
			}
		})
	}
}
