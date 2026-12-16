---
id: T-008
title: Test ListCache recovery from an undecodable cached value
type: chore
status: in-review
plan: auto
---

## Context
`cache/cache.go:57-61` discards a cached value that does not decode and reads Postgres. No test covers it;
`integration_test.go` covers only cold, warm and invalidated cases.

## Acceptance criteria
- [ ] An integration test (`//go:build integration`, real Redis and Postgres) sets the durable list key to `not json`.
- [ ] `List()` returns the Postgres rows with no error, and the key then holds valid JSON.

## How we'll know it worked
A corrupted cache entry is proven to heal itself rather than fail requests.

## Out of scope
Changing cache behaviour.

## Issue
Closes #58
