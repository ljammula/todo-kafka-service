---
type: structure-outline
repos:
  - identifier: todo-service
    sha: d4ab8f577aed464a40235a1a1ffa9e7e2dbf48a4
---

# Outline: consumer retries a failed save in place

Extract the loop from `cmd/consumer/main.go` into a `consumer` type behind two small interfaces, add
the retry with capped backoff, and cover each acceptance criterion with a fake-based test. Two phases:
tests plus extraction, then docs.

## Desired End State

A failed save blocks the partition and is retried until it succeeds or the context ends. No later
message is fetched or committed meanwhile.

## Implementation Overview

- [ ] Phase 1: Tested `consumer` type with retry; `main()` uses it
- [ ] Phase 2: Docs match the behaviour

## Phase 1: Tested `consumer` type with retry; `main()` uses it

Red first (tdd skill): write `loop_test.go`, see it fail to compile, then write `loop.go`.

### Change Outline

```text
cmd/consumer/
├── main.go        # wiring only; calls consumer.Run
├── loop.go        # new
└── loop_test.go   # new
```

```go
// loop.go
type messageSource interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
}
type todoStore interface {
	AddWithID(id, title string, createdAt time.Time) error
}
var (
	_ messageSource = (*kafka.Reader)(nil)
	_ todoStore     = (*pgstore.Store)(nil)
)

type consumer struct {
	src        messageSource
	store      todoStore
	invalidate func(context.Context) error
	base, max  time.Duration // backoff
}

func (c *consumer) Run(ctx context.Context) error          // fetch loop; returns wrapped fetch/ctx error
func (c *consumer) handle(ctx context.Context, msg kafka.Message) error
func (c *consumer) persist(ctx context.Context, evt event.TodoCreated) error // retries until saved
func backoffDelay(attempt int, base, max time.Duration) time.Duration
func wait(ctx context.Context, d time.Duration) error      // timer + select on ctx.Done
```

`handle` returns an error only for a cancelled context; it logs malformed, cache and commit failures
as today and the loop continues. `main()` builds the reader and store as now, sets
`base: 500ms, max: 10s`, and `log.Fatalf("consumer: %v", c.Run(ctx))`. Each function stays far under
25 decision points.

Tests in `loop_test.go`, table-driven with `t.Run`, fakes record an ordered event log:

| Criterion | Test case |
| --- | --- |
| A fails, nothing later fetched/committed until A saved | queue [A, B], store fails A twice: log shows store A, A, A, commit A, store B, commit B; commits == [A, B] |
| N failures then success: N+1 store calls, one commit | table over N = 0, 1, 3 |
| Cancelled during backoff returns ctx error, no commit | store cancels ctx on first failure, `base` = 1 h; `errors.Is(err, context.Canceled)`, zero commits |
| Malformed committed and skipped | queue [bad, A]: store not called for bad, commits == [bad, A] |
| Backoff capped | `TestBackoffDelay` table: doubles, then equals `max`, no overflow at large attempts |
| Kept behaviour | invalidate error and commit error are logged and the loop continues; invalidate runs once, after the save |
| Fetch error | source returns an error: `Run` returns it wrapped |

The test source returns `io.EOF`-style sentinel when its queue is empty so `Run` returns.

### Validation

#### Automated Verification

- [ ] `go test -race ./cmd/consumer/...` - the new tests pass; they fail to compile before `loop.go`
- [ ] `go test ./... -run TestFunctionComplexity` - no function over 25
- [ ] `./scripts/check.sh` - the gate (tidy, gofmt, vet, lint, build, race tests, coverage, govulncheck, `make verify`)

#### Manual Verification

None needed; the criteria are unit-testable. Optionally stop Postgres under a running consumer and
see the retry log lines, then start it and see the todo land.

## Phase 2: Docs match the behaviour

### Change Outline

```diff
 README.md (step 6)
-|       fails -> offset not committed, redelivered later             |
+|       fails -> same message retried (capped backoff), none after it |
 ARCHITECTURE.md (Delivery contract row)
+ ... a failed insert is retried in place; later messages wait
```

Keep the README box width. No code change.

### Validation

#### Automated Verification

- [ ] `./scripts/check.sh` - still passes

#### Manual Verification

Read the two lines for accuracy against `loop.go`.

## Open Questions

Backoff numbers (500 ms / 10 s) and unbounded retry of every error are recommendations from the
design discussion; poison messages need the out-of-scope dead-letter topic. The ticket has no
"How we'll know it worked" section, so none is checked here.
