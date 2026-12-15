---
type: design-discussion
repos:
  - identifier: todo-service
    sha: d4ab8f577aed464a40235a1a1ffa9e7e2dbf48a4
---

# Design Discussion: Consumer retries a failed save in place

Unattended run: each open question has a recommendation and the outline follows it.

## Summary of the Request

T-002: after a failed save the consumer must keep retrying that message, with a capped backoff,
fetch and commit nothing later, and be unit-testable behind small interfaces.

## Current State

During a Postgres outage the consumer logs a failure per message, keeps fetching, and the first
message saved after recovery commits past every failed one. Those todos never reach Postgres.

## Desired End State

During an outage the consumer logs a retry, waits (500 ms doubling to a 10 s cap), and tries the same message
again. Nothing later is fetched. When Postgres returns, the message is saved, the cache invalidated,
the offset committed, and the loop moves on. A cancelled context ends the loop with its error and no
commit. A malformed message is still committed and skipped.

## Scope

In: the loop, its interfaces, tests, README/ARCHITECTURE wording.
Out: dead-letter topic, signal handling, `AddWithID` changes (so no per-call timeout or cancellation
of an in-flight insert).

Design guide spec decisions 1-5 (delivery, caching, new infrastructure, upstream calls, stored
data): Not applicable. No interface, topic, table, key, config variable or event shape changes.

## Proposed End State Architecture

Move the loop out of `main()` into a type in the same package, `cmd/consumer/loop.go`. `main()`
keeps the wiring and calls `Run`.

```diff
 main.go
-  for { fetch; unmarshal; AddWithID; invalidate; commit }
+  c := &consumer{src: reader, store: store, invalidate: ..., backoff: ...}
+  log.Fatalf("consumer: %v", c.Run(ctx))
 loop.go (new)
+  type messageSource interface { FetchMessage; CommitMessages }
+  type todoStore interface { AddWithID }
+  consumer.Run -> handle -> persist (retry loop) -> wait
```

```text
Run
  loop: msg = src.FetchMessage(ctx)        error -> return wrapped
    handle(msg)
      unmarshal bad -> commit, return
      persist(evt)
        for attempt = 0..
          store.AddWithID ok -> break
          log; wait(ctx, delay(attempt))   ctx done -> return ctx error, no commit
      invalidate (log only)
      commit (log only on error)
```

Retries are unbounded: the ticket says A is retried until saved. `delay(attempt)` doubles from
`base` to `max`. Backoff values are struct fields so tests use microseconds or an hour.

Wait uses `time.NewTimer` plus `select` on `ctx.Done()`, no goroutine.

### What this reuses, extends or removes

- Reuses `kafka.Reader` and `*pgstore.Store` unchanged: both satisfy the two new interfaces by
  method set (compile-time assertions in `loop.go`).
- Reuses `cache.InvalidateDurableList` unchanged, passed as a `func(context.Context) error` built in
  `main()`.
- Reuses the existing per-outcome handling (malformed, cache error, commit error) by moving it.
- Removes the inline loop and its stale "redelivered on restart" comment from `main()`; `main()`
  drops in size.
- Adds only: `loop.go` (about 80 lines) and `loop_test.go`. No new dependency, no package state.

## Design Questions

### 1. Where does the retry loop live?

- A: new `loop.go` in `cmd/consumer`, package `main` (recommended). Matches the ticket ("extract the
  loop"), the repo's habit of in-package tests, and needs no new package.
- B: a new `internal/` package. More reach than one consumer needs.
Recommendation: A.

### 2. Retry every error forever, or only some?

- A: every `AddWithID` error, without limit (recommended). Matches the ticket; the insert is
  idempotent. Risk: a poison message (a constraint error that never clears) blocks the partition.
  Each attempt is logged at most once per backoff, so the problem is visible.
- B: classify errors (transient vs. permanent). Needs `pgx`/`lib/pq` error inspection and a place for
  the failed message to go (a dead-letter topic, out of scope).
Recommendation: A; the poison-message case becomes a follow-up ticket with the dead-letter topic.

### 3. Backoff values

Recommendation: base 500 ms, doubling, cap 10 s, no jitter (one consumer instance per group member;
jitter adds an option the ticket does not need). The ticket gives no numbers; change the two
constants in `main()` if the operator prefers others.

### 4. Integration test for the loop

The guide asks for an integration test where code touches a real broker. The loop touches only
interfaces; the real adapters are guarded by compile-time assertions and the wiring is unchanged
(today it has no integration test either). Recommendation: no new integration test; unit tests with
fakes as the ticket asks. Alternative: a tagged test with Kafka and Postgres stopped mid-run, which
needs service control the compose harness does not offer.

## Resolved Design Questions

None (unattended run).

## Patterns to Follow

- Small interfaces declared where used, concrete type in `main()` (standards "Dependencies passed
  in"). Example: `cache.NewListCache(rdb, next Lister, ttl)` takes a `Lister`.
- Table-driven tests with `t.Run` and in-file fakes (`main_test.go`).
- Errors wrapped with `%w`; `errors.Is(err, context.Canceled)` stays true. Log once where handled:
  `persist` logs each failed attempt (it handles the error by retrying); `Run` returns only fetch
  and context errors, `main()` logs them fatally, as `log.Fatalf("fetch message: ...")` does today.
- Docs move with the code: README step 6 and the ARCHITECTURE delivery row.
