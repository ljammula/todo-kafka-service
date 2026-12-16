---
id: T-006
title: Use lowercase JSON keys on GET /todos/durable
type: bug
status: in-review
plan: auto
---

## Context
`pgstore.Todo` (`pgstore/pgstore.go:21-26`) has no json tags, so GET `/todos/durable` returns
`{"ID":..,"Title":..,"Done":..,"CreatedAt":..}` while GET `/todos` returns `id`, `title`, `done`. The list is also
cached in Redis (`cache/cache.go`).

## Acceptance criteria
- [ ] GET `/todos/durable` returns keys `id`, `title`, `done`, `created_at`.
- [ ] A test asserts the raw JSON keys (not a decode back into the struct).
- [ ] A value cached before the change still loads (Go decodes keys case-insensitively); the cache round-trip still works.

## How we'll know it worked
Both list endpoints return the same key names.

## Out of scope
Adding fields; changing `/todos`.

## Issue
Closes #56
