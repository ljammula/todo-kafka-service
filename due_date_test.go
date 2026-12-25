package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func checkDate(t *testing.T, s *server, path, method, body string, status int, want string) string {
	t.Helper()
	w := handler(s, path, method, body)
	var todo map[string]json.RawMessage
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &todo) != nil || string(todo["due_date"]) != want {
		t.Fatalf("%s %s got %d %s, want %d due_date %s", method, path, w.Code, w.Body, status, want)
	}
	var id string
	if err := json.Unmarshal(todo["id"], &id); err != nil {
		t.Fatal(err)
	}
	return "/" + id
}

func TestCreateDueDate(t *testing.T) {
	s := newTestServer()
	checkDate(t, s, "", "POST", `{"title":"none"}`, 201, "")
	path := checkDate(t, s, "", "POST", `{"title":"dated","due_date":"2026-12-31"}`, 201, `"2026-12-31"`)
	checkDate(t, s, path, "GET", "", 200, `"2026-12-31"`)
}

func TestCreatePublishesDueDate(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"with a date", `{"title":"dated","due_date":"2026-12-31"}`, `"2026-12-31"`},
		{"without a date", `{"title":"none"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer()
			recorder := &recordingPublisher{}
			s.publisher = recorder
			checkDate(t, s, "", "POST", tc.body, 201, tc.want)
			if len(recorder.events) != 1 {
				t.Fatalf("published %d events, want 1", len(recorder.events))
			}
			raw, err := json.Marshal(recorder.events[0])
			if err != nil {
				t.Fatal(err)
			}
			var evt map[string]json.RawMessage
			if err := json.Unmarshal(raw, &evt); err != nil {
				t.Fatal(err)
			}
			if got, ok := evt["due_date"]; string(got) != tc.want || ok != (tc.want != "") {
				t.Errorf("event %s, want due_date %s", raw, tc.want)
			}
		})
	}
}

func TestInvalidDueDate(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "PATCH"} {
		for _, date := range []string{`"2026-02-29"`, `"2026-1-01"`, `""`, `42`, `null`, `"0000-01-01"`} {
			if method == "PATCH" && date == "null" {
				continue
			}
			s := newTestServer()
			path := checkDate(t, s, "", "POST", `{"title":"original","due_date":"2024-02-29"}`, 201, `"2024-02-29"`)
			if method == "POST" {
				path = ""
			}
			before := s.todos.List()[0]
			w := handler(s, path, method, `{"title":"changed","done":true,"due_date":`+date+`}`)
			if got := s.todos.List(); w.Code != 400 || len(got) != 1 || got[0] != before {
				t.Errorf("%s %s: status %d, store %v", method, date, w.Code, got)
			}
		}
	}
}

func TestPatchDueDate(t *testing.T) {
	s := newTestServer()
	path := checkDate(t, s, "", "POST", `{"title":"original","due_date":"2026-12-31"}`, 201, `"2026-12-31"`)
	checkDate(t, s, path, "PATCH", `{"done":true}`, 200, `"2026-12-31"`)
	checkDate(t, s, path, "PATCH", `{"due_date":null}`, 200, "")
	checkDate(t, s, path, "GET", "", 200, "")
	checkDate(t, s, path, "PATCH", `{"due_date":"2024-02-29"}`, 200, `"2024-02-29"`)
	if w := handler(s, "/missing", "PATCH", `{"due_date":null}`); w.Code != 404 {
		t.Fatal(w.Code)
	}
}
func TestPutDueDate(t *testing.T) {
	s := newTestServer()
	path := checkDate(t, s, "", "POST", `{"title":"original"}`, 201, "")
	checkDate(t, s, path, "PUT", `{"title":"new","due_date":"2026-12-31"}`, 200, `"2026-12-31"`)
	checkDate(t, s, path, "PUT", `{"title":"new"}`, 200, "")
}

func checkOverdue(t *testing.T, s *server, query, want string) {
	t.Helper()
	w := handler(s, "?overdue="+query, "GET", "")
	var todos []Todo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &todos) != nil || todos == nil {
		t.Fatalf("%s: %d %s", query, w.Code, w.Body)
	}
	var ids []string
	for _, todo := range todos {
		ids = append(ids, todo.ID)
	}
	if got := strings.Join(ids, ","); got != want {
		t.Errorf("%s got %q want %q", query, got, want)
	}
}

func seedOverdue() *server {
	s := newTestServer()
	s.todos.now = func() time.Time { return time.Date(2030, 12, 31, 20, 0, 0, 0, time.FixedZone("west", -5*3600)) }
	s.todos.todos = []Todo{
		{ID: "done", Done: true, DueDate: "2030-12-30"},
		{ID: "none"},
		{ID: "past", DueDate: "2030-12-31"},
		{ID: "today", DueDate: "2031-01-01"},
		{ID: "future", DueDate: "2031-01-02"},
	}
	return s
}
func TestOverdueUTC(t *testing.T) {
	s := seedOverdue()
	checkOverdue(t, s, "true", "past")
	checkOverdue(t, s, "false", "done,none,today,future")
}

func TestOverdueQuery(t *testing.T) {
	s := seedOverdue()
	checkOverdue(t, s, "true&done=false", "past")
	checkOverdue(t, s, "true&done=true", "")
	checkOverdue(t, s, "false&done=false&limit=1", "none")
	for _, value := range []string{"", "TRUE", "1", "yes", "true&overdue=false"} {
		if w := handler(s, "?overdue="+value, "GET", ""); w.Code != 400 {
			t.Errorf("overdue=%s got %d", value, w.Code)
		}
	}
}
