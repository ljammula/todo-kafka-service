---
id: T-001
title: Due dates on todos and an overdue filter
type: feature
status: in-review
---

## Context
From issue #33. Todos have no due date, so a client cannot ask which todos are overdue.
Clients use the in-memory HTTP API in `main.go` (`Store`, `GET /todos`, which already filters by `done`).
Scope: the in-memory store and handlers only.

## Acceptance criteria
- [ ] `POST /todos` with `"due_date": "2026-12-31"` returns the todo with `"due_date": "2026-12-31"`; a todo created without one has no `due_date` in its JSON (omitted, not `""`).
- [ ] `POST`, `PUT` or `PATCH` with a `due_date` that is not a valid `YYYY-MM-DD` date returns 400 and changes nothing.
- [ ] `PATCH /todos/{id}` with `"due_date": null` clears the due date; a `PATCH` without the key leaves it unchanged.
- [ ] `GET /todos?overdue=true` returns exactly the todos that are not done and whose `due_date` is before today (UTC); todos without a due date are never overdue; the store takes the current date from an injectable clock so tests are deterministic.
- [ ] `GET /todos?overdue=true&done=false` combines both filters; `overdue` with any value other than `true` or `false` returns 400.

## Out of scope
`pgstore` and `migrations/`; no schema change, no new dependency.
