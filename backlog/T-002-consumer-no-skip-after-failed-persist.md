---
id: T-002
title: The consumer must not move past a message it failed to save
type: bug
status: in-review
---

## Context
In `cmd/consumer/main.go`, when saving a todo fails the loop logs "offset not committed, will retry" and
`continue`s to the next message. A Kafka group offset is a high-water mark: when the next message commits,
the failed one is skipped for good. A short Postgres outage silently loses todos.

## Acceptance criteria
- [ ] When saving message A fails, the consumer retries A with a capped backoff and does not fetch or commit
      any later message until A is saved; A is committed once it is saved.
- [ ] If saving fails N times and then succeeds, the store is called N+1 times and commit once.
- [ ] If the context is cancelled during the backoff, the loop returns the context's error without committing.
- [ ] A malformed message is still committed and skipped, as today.
- [ ] Unit tests cover these with fakes (no Kafka or Postgres): extract the loop behind small interfaces.

## Out of scope
A dead-letter topic; graceful shutdown on signals; changes to the idempotent insert.
