---
date: 2026-12-15
repos:
  - identifier: "todo-service"
    sha: d4ab8f577aed464a40235a1a1ffa9e7e2dbf48a4
topic: "Consumer message loop"
type: research
tags: [research, consumer, kafka, postgres]
status: complete
flow: design-discussion
---

# Research: Consumer message loop

## Research Question

The six questions in `02-research-questions-consumer-loop.md`.

## Research Methodology

Read from code and docs; no check was run except `git rev-parse HEAD`.

## Summary

`cmd/consumer/main.go` is one `main()` that wires Redis, Postgres and a `kafka.Reader` and then runs
an inline `for` loop. Nothing in it is testable: no interface, no test file exists for the package.

On a save error the loop logs and `continue`s without committing. The process keeps fetching.
kafka-go's group commit stores the offset of the message it is given, so the next successful commit
moves the group past the failed message. The comment "redelivered on restart" is true only if no
later message commits first; that is the bug.

`AddWithID` is idempotent (`ON CONFLICT (id) DO NOTHING`), so retrying the same message is safe.

## Detailed Findings

### 1. Each outcome in the loop has a fixed handling today

`cmd/consumer/main.go:62-102`

| Outcome | Today |
| --- | --- |
| Fetch error | `log.Fatalf` (exits the process; also on a cancelled context) |
| Malformed JSON | log, commit, `continue` |
| `AddWithID` error | log "offset not committed, will retry", `continue` (the bug) |
| Cache invalidate error | log only; commit still happens |
| Commit error | log, `continue` (no "persisted" log) |

```text
for
  msg = FetchMessage(ctx)            fatal on error
  unmarshal -> bad? commit, next
  AddWithID  -> err? log, next       <- skips A once B commits
  InvalidateDurableList (log only)
  CommitMessages (log on error)
```

The context is `context.Background()`; graceful shutdown is out of scope.

### 2. kafka-go commits a high-water mark per partition

`CommitMessages` (kafka-go v0.4.47, `reader.go:876`) builds commits from the given messages via
`makeCommits` and sends them to the commit loop; it honours `ctx` and returns `ctx.Err()` when
cancelled. `FetchMessage` never auto-commits in group mode. The reader keeps prefetching, so a failed,
uncommitted message does not stop later fetches. A commit of offset B therefore covers A.

A commit failure after a successful save is harmless: the next commit covers it, and the insert is
idempotent on redelivery.

### 3. `AddWithID` is idempotent but takes no context

`pgstore/pgstore.go:79`: `db.Exec(...)` via `database/sql` (lib `postgres` driver, `sql.Open` at
line 39), returns the raw error. No context, no timeout. The ticket puts changes to the insert out of
scope, so a store call cannot be cancelled mid-flight; cancellation can only be seen between attempts.

`cache.InvalidateDurableList(ctx, rdb *redis.Client)` (`cache/cache.go:108`) takes a context and
applies its own 100 ms-class timeout (`redisCallTimeout`).

### 4. Tests

No test covers `cmd/consumer`. Root tests (`main_test.go`) use table-driven `t.Run` with in-package
fakes (e.g. a store replaced by assignment). Integration tests carry the `integration` tag
(`integration_test.go`) and need real services; none starts the consumer loop. `pgstore/pgstore_test.go`
tests the store. Unit coverage floor in the gate: 40% (`scripts/check.sh:7`).

### 5. Limits that bind new code

- `complexity_test.go`: at most 25 decision points per function; walks every `.go` file, so
  `cmd/consumer` is covered.
- `.golangci.yml` (new issues only): `funlen` 80 lines / 50 statements, `errorlint`, `unparam`,
  `gocritic`, `gosec`, `errcheck` with blank-check.
- Design guide: consumer commits only after the durable write succeeds and is idempotent; wrap errors
  with `%w`; small interfaces declared where used; fakes in unit tests; table-driven tests; 5 s
  timeout for a consumer call outside a request; spec decisions 1-5 are "Not applicable" for a bug
  fix that changes no interface.
- Standards: log a failure once where handled; no new package-level state; follow existing patterns.

### 6. Docs that state the failure behaviour

- `README.md:29`: "fails -> offset not committed, redelivered later".
- `ARCHITECTURE.md:26`: delivery contract "commits the offset after the insert".
Both stay true in spirit but the README line describes the old behaviour.

## Code References

- `cmd/consumer/main.go` - whole consumer (exhaustive)
- `pgstore/pgstore.go:71-86` - `AddWithID`
- `cache/cache.go:108` - `InvalidateDurableList`
- `event/event.go` - `TodoCreated`
- `complexity_test.go`, `.golangci.yml`, `scripts/check.sh`
- kafka-go `reader.go` `FetchMessage` (813), `CommitMessages` (876)

## Architecture Documentation

API publishes `todos.created`; one consumer group `todo-consumer` reads, inserts, invalidates the
Redis list, then commits (`ARCHITECTURE.md:24-27`).

## Open Questions

- What the group does when a poison message fails every retry (e.g. a constraint error): not
  determined by the code; every `AddWithID` error is treated alike today.
