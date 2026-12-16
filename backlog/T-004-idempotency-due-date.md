---
id: T-004
title: Return 422 when an Idempotency-Key is reused with a different due_date
type: bug
status: in-review
plan: auto
---

## Context
`main.go:318` compares only `prior.Title` when a key is reused, and `idempotencyRecord` (`idempotency.go:29-32`)
stores only the title. POST `{"title":"a","due_date":"2026-01-01"}` with key K, then POST
`{"title":"a","due_date":"2026-02-02"}` with key K returns 201 with `Idempotent-Replayed: true` and the old due date.
A different title already returns 422 (`idempotency_test.go:121`).

## Acceptance criteria
- [ ] Same key, same title, different `due_date` returns 422 and publishes nothing.
- [ ] Same key with the same title and `due_date` still replays; no `due_date` on both calls still replays.
- [ ] Unit tests in `idempotency_test.go` with the existing fakes cover each case.

## How we'll know it worked
A retried POST that changes the due date is refused instead of silently returning the old todo.

## Out of scope
Changing the record's Redis key or TTL.

## Issue
Closes #54
