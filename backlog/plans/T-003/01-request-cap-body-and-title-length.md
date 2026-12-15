---
type: request
repos:
  - identifier: todo-service
    sha: 031cb8aa692e622900c61f309612658ee43736f5
---

# Original Request: Cap the request body size and the title length

Plan `backlog/T-003-cap-body-and-title-length.md` (no code). POST, PUT and PATCH in `main.go` decode `r.Body` with no limit and titles are only checked for blank.

Acceptance criteria:
- Body over 1 MiB on POST, PUT or PATCH returns 413; nothing published, nothing stored.
- Title over 500 runes returns 400; exactly 500 is accepted.
- Normal requests behave as before.
- Unit tests with `httptest` and the existing publisher stub cover each case.

Out of scope: server timeouts, rate limiting, changing existing status codes.

## Source Pointers

`backlog/T-003-cap-body-and-title-length.md`, `main.go`, `main_test.go`, `idempotency_test.go`, `complexity_test.go`, `docs/engineering-standards.md`, `docs/design-guide/go-service.md`, `README.md`.
