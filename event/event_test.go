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

func TestKnown(t *testing.T) {
	for _, tc := range []struct {
		name      string
		eventType string
		want      bool
	}{
		{"created", "todos.created", true},
		{"deleted", "todos.deleted", true},
		{"empty", "", false},
		{"unknown", "todos.updated", false},
		{"different case", "Todos.Created", false},
		{"padded", " todos.created ", false},
		{"overridden deleted topic", "team.deleted", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Known(tc.eventType); got != tc.want {
				t.Errorf("Known(%q) = %v, want %v", tc.eventType, got, tc.want)
			}
		})
	}
}
