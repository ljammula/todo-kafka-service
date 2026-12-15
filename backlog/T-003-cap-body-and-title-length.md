---
id: T-003
title: Cap the request body size and the title length
type: security
status: in-review
---

## Context
The POST, PUT and PATCH handlers in `main.go` decode `r.Body` with no size limit, and titles are only checked
for being blank, so an arbitrarily large title goes into memory, Kafka and Postgres.

## Acceptance criteria
- [ ] A body over 1 MiB on POST, PUT or PATCH returns 413; nothing is published and nothing is stored.
- [ ] A title over 500 characters (runes) returns 400; a title of exactly 500 is accepted.
- [ ] Normal requests behave exactly as before.
- [ ] Unit tests with `httptest` and the existing publisher stub cover each case.

## Out of scope
Server timeouts; rate limiting; changing existing status codes.
