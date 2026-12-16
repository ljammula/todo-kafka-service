package event

import "testing"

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
