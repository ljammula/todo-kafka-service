package pgstore

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTodoUnmarshalLegacyKeys(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	newer := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name string
		body string
		want Todo
	}{
		{"new keys", `{"id":"a","title":"t","done":true,"created_at":"2026-01-02T03:04:05Z"}`,
			Todo{ID: "a", Title: "t", Done: true, CreatedAt: at}},
		{"old keys", `{"ID":"a","Title":"t","Done":true,"CreatedAt":"2026-01-02T03:04:05Z"}`,
			Todo{ID: "a", Title: "t", Done: true, CreatedAt: at}},
		{"both, new key wins", `{"created_at":"2027-01-01T00:00:00Z","CreatedAt":"2026-01-02T03:04:05Z"}`,
			Todo{CreatedAt: newer}},
		{"mixed case", `{"Id":"a","tItle":"t"}`, Todo{ID: "a", Title: "t"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got Todo
			if err := json.Unmarshal([]byte(test.body), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
		})
	}

	t.Run("invalid json", func(t *testing.T) {
		var got Todo
		if err := json.Unmarshal([]byte(`{"id":`), &got); err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("list of old entries", func(t *testing.T) {
		var got []Todo
		body := `[{"ID":"a","CreatedAt":"2026-01-02T03:04:05Z"},{"ID":"b","CreatedAt":"2026-01-02T03:04:05Z"}]`
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || !got[1].CreatedAt.Equal(at) {
			t.Fatalf("got %+v", got)
		}
	})
}
