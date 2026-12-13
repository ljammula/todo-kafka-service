package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func checkDate(t *testing.T, path, method, body string, status int, want string) string {
	t.Helper()
	w := handler(path, method, body)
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
	resetStore()
	checkDate(t, "", "POST", `{"title":"none"}`, 201, "")
	path := checkDate(t, "", "POST", `{"title":"dated","due_date":"2026-12-31"}`, 201, `"2026-12-31"`)
	checkDate(t, path, "GET", "", 200, `"2026-12-31"`)
}

func TestInvalidDueDate(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "PATCH"} {
		for _, date := range []string{`"2026-02-29"`, `"2026-1-01"`, `""`, `42`, `null`} {
			if method == "PATCH" && date == "null" {
				continue
			}
			resetStore()
			path := checkDate(t, "", "POST", `{"title":"original","due_date":"2024-02-29"}`, 201, `"2024-02-29"`)
			if method == "POST" {
				path = ""
			}
			before := store.List()[0]
			w := handler(path, method, `{"title":"changed","done":true,"due_date":`+date+`}`)
			if got := store.List(); w.Code != 400 || len(got) != 1 || got[0] != before {
				t.Errorf("%s %s: status %d, store %v", method, date, w.Code, got)
			}
		}
	}
}

func TestPatchDueDate(t *testing.T) {
	resetStore()
	path := checkDate(t, "", "POST", `{"title":"original","due_date":"2026-12-31"}`, 201, `"2026-12-31"`)
	checkDate(t, path, "PATCH", `{"done":true}`, 200, `"2026-12-31"`)
	checkDate(t, path, "PATCH", `{"due_date":null}`, 200, "")
	checkDate(t, path, "GET", "", 200, "")
	checkDate(t, path, "PATCH", `{"due_date":"2024-02-29"}`, 200, `"2024-02-29"`)
	if w := handler("/missing", "PATCH", `{"due_date":null}`); w.Code != 404 {
		t.Fatal(w.Code)
	}
}
func TestPutDueDate(t *testing.T) {
	resetStore()
	path := checkDate(t, "", "POST", `{"title":"original"}`, 201, "")
	checkDate(t, path, "PUT", `{"title":"new","due_date":"2026-12-31"}`, 200, `"2026-12-31"`)
	checkDate(t, path, "PUT", `{"title":"new"}`, 200, "")
}

func checkOverdue(t *testing.T, query, want string) {
	t.Helper()
	w := handler("?overdue="+query, "GET", "")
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

func seedOverdue() {
	resetStore()
	store.now = func() time.Time { return time.Date(2030, 12, 31, 20, 0, 0, 0, time.FixedZone("west", -5*3600)) }
	store.todos = []Todo{
		{ID: "done", Done: true, DueDate: "2030-12-30"},
		{ID: "none"},
		{ID: "past", DueDate: "2030-12-31"},
		{ID: "today", DueDate: "2031-01-01"},
		{ID: "future", DueDate: "2031-01-02"},
	}
}
func TestOverdueUTC(t *testing.T) {
	seedOverdue()
	checkOverdue(t, "true", "past")
	checkOverdue(t, "false", "done,none,today,future")
}

func TestOverdueQuery(t *testing.T) {
	seedOverdue()
	checkOverdue(t, "true&done=false", "past")
	checkOverdue(t, "true&done=true", "")
	checkOverdue(t, "false&done=false&limit=1", "none")
	for _, value := range []string{"", "TRUE", "1", "yes", "true&overdue=false"} {
		if w := handler("?overdue="+value, "GET", ""); w.Code != 400 {
			t.Errorf("overdue=%s got %d", value, w.Code)
		}
	}
}
