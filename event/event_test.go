package event

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTodoCreatedValid(t *testing.T) {
	for _, tc := range []struct {
		name string
		evt  TodoCreated
		want bool
	}{
		{"zero value", TodoCreated{}, false},
		{"empty id", TodoCreated{Title: "x"}, false},
		{"empty title", TodoCreated{ID: "A"}, false},
		{"blank title", TodoCreated{ID: "A", Title: " \t "}, false},
		{"valid", TodoCreated{ID: "A", Title: "x"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.evt.Valid(); got != tc.want {
				t.Errorf("Valid() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTodoCreatedDueDate(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		ok   bool
	}{
		{"no key", `{"id":"A","title":"x"}`, true},
		{"valid", `{"id":"A","title":"x","due_date":"2026-12-31"}`, true},
		{"leap day", `{"id":"A","title":"x","due_date":"2024-02-29"}`, true},
		{"not a leap year", `{"id":"A","title":"x","due_date":"2026-02-29"}`, false},
		{"unpadded month", `{"id":"A","title":"x","due_date":"2026-1-01"}`, false},
		{"empty", `{"id":"A","title":"x","due_date":""}`, false},
		{"number", `{"id":"A","title":"x","due_date":42}`, false},
		{"null", `{"id":"A","title":"x","due_date":null}`, false},
		{"year zero", `{"id":"A","title":"x","due_date":"0000-01-01"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var evt TodoCreated
			if err := json.Unmarshal([]byte(tc.raw), &evt); (err == nil) != tc.ok {
				t.Fatalf("decode %s: err = %v, want ok=%t", tc.raw, err, tc.ok)
			}
			if !tc.ok {
				return
			}
			// Encoding it again shows both the kept date and the wire format.
			got, err := json.Marshal(evt)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.raw {
				t.Errorf("encoded %s, want %s", got, tc.raw)
			}
		})
	}
}

func TestTodoDeleted(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name string
		evt  TodoDeleted
		want bool
	}{
		{"valid", TodoDeleted{"A", now}, true},
		{"empty", TodoDeleted{"", now}, false},
		{"blank", TodoDeleted{" ", now}, false},
		{"zero time", TodoDeleted{ID: "A"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(tc.evt)
			if err != nil {
				t.Fatal(err)
			}
			var got TodoDeleted
			if err := json.Unmarshal(body, &got); err != nil || got != tc.evt || got.Valid() != tc.want {
				t.Fatalf("decoded %+v, err %v, want %+v valid=%t", got, err, tc.evt, tc.want)
			}
		})
	}
}

func TestTopics(t *testing.T) {
	for _, tc := range []struct{ name, override, created, deleted string }{
		{"default", "", "todos.created", "todos.deleted"},
		{"explicit default", "todos.created", "todos.created", "todos.deleted"},
		{"custom", "team", "team", "team.deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if a, b := Topics(tc.override); a != tc.created || b != tc.deleted {
				t.Fatalf("got %q and %q", a, b)
			}
		})
	}
}
