---
id: T-007
title: Add a limit query parameter to GET /todos/durable
type: feature
status: in-review
plan: auto
---

## Context
GET `/todos` supports `limit` (`main.go:244-260`, `TestListLimit`); `handleTodosDurable` (`main.go:478-508`) does not.

## Acceptance criteria
- [ ] `limit=N` returns the first N rows after the `done` filter, oldest first.
- [ ] `limit=0`, `limit=-1`, `limit=x` or a repeated `limit` returns 400 before the store is read.
- [ ] No `limit` behaves as today; unit tests use `fakeDurable`.

## How we'll know it worked
A client can page the durable list the same way as `/todos`.

## Out of scope
Offsets or cursors; changing the cache key.

## Issue
Closes #57
