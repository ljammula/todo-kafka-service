---
type: request
repos:
  - identifier: todo-service
    sha: d4ab8f577aed464a40235a1a1ffa9e7e2dbf48a4
---

# Original Request: Consumer must not move past a message it failed to save

Ticket T-002 (bug). In `cmd/consumer/main.go`, when saving a todo fails the loop logs
"offset not committed, will retry" and `continue`s. A Kafka group offset is a high-water mark: when
the next message commits, the failed one is skipped for good. A short Postgres outage silently loses
todos.

Acceptance criteria:
- Save of A fails: retry A with a capped backoff; fetch and commit no later message until A is saved;
  commit A once saved.
- Fails N times then succeeds: store called N+1 times, one commit.
- Context cancelled during the backoff: the loop returns the context's error without committing.
- A malformed message is still committed and skipped.
- Unit tests with fakes (no Kafka or Postgres): extract the loop behind small interfaces.

Out of scope: dead-letter topic; graceful shutdown on signals; changes to the idempotent insert.

## Source Pointers

- `backlog/T-002-consumer-no-skip-after-failed-persist.md`
- `cmd/consumer/main.go`, `pgstore/pgstore.go` (`AddWithID`), `cache/cache.go` (`InvalidateDurableList`)
- `docs/design-guide/go-service.md`, `docs/engineering-standards.md`, `ARCHITECTURE.md`, `README.md`
