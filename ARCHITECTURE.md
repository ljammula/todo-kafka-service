# Todo Service — Architecture

## Repo layout

| Path | What it is |
|---|---|
| `main.go`, `delete.go`, `id.go`, `idempotency.go`, `kafka.go`, `publisher.go`, `shutdown.go`, `summary.go` | The API process (package `main`): HTTP handlers, the in-memory todo store, the idempotency store, the Kafka publisher, the server and its clean stop |
| `cmd/consumer/` | The consumer process: `todos.created` and `todos.deleted` events into Postgres |
| `pgstore/` | Postgres access; each process opens at most 20 connections, callers past that wait |
| `migrations/`, `internal/dbmigrate/`, `cmd/db-migrate/` | Embedded SQL migrations and the `golang-migrate` command |
| `cache/` | Redis read-through cache for the durable list |
| `event/` | Shared `TodoCreated` and `TodoDeleted` types, the `Date` type both processes validate with, and topic names |
| `docs/design-guide/go-service.md` | The team design guide buildgate's spec drafting and planning read (`design_guide: go-service` in `.factory.yml`) |

Handlers live in package `main` and reach their dependencies through
interfaces declared there (`DurableLister`, `EventPublisher`,
`IdempotencyStore`). New dependencies follow the same shape; there is no
separate service package.

## Service facts for design decisions

| Fact | Value |
|---|---|
| Processes | Two: the API and the consumer. The API keeps its own in-memory todos, so they are per process |
| Write path | `POST /todos` publishes `todos.created` to Kafka; the consumer inserts into Postgres. A todo is durable only after the consumer has handled its event |
| Delivery contract | At-least-once: the consumer inserts with `ON CONFLICT (id) DO NOTHING` unless the id was deleted, and commits the offset after the insert; a failed insert is retried in place, later messages wait; a malformed or invalid event (bad `due_date`, empty id, blank title) is committed without saving |
| Cache | Redis, shared: `todos:durable:list`, TTL 30 s, deleted by the consumer after an insert or delete. A Redis error reads Postgres and skips the write-back |
| Idempotency | `Idempotency-Key` on `POST /todos`: Redis claim for 30 s, result kept 24 h |
| Timeouts in use | Redis cache call 100 ms; idempotency store call 2 s; Kafka publish 10 s; API request headers 5 s; API stop 15 s for running requests, then 1 s to close the clients; consumer offset commit 5 s, closing its clients 3 s, its whole stop 10 s |
| Other services called | None |

### Stopping the API

The API registers for SIGTERM and interrupt once its port is open. Until then
Go's default action ends the process, even while Redis or Postgres hangs. On
the first signal `serveUntilStopped` (`shutdown.go`):

1. Refuses new connections and waits up to 15 s for running requests.
2. Closes the Postgres, Kafka and Redis clients, up to 1 s in total. Kafka's
   `Close` can hang: it waits for batches still being written. A `Close` that
   returns an error is only logged.
3. Exits 0.

If requests are still running after 15 s, it closes their connections, logs
that it gave up and exits 1. It waits for no handler and closes no client, so a
publish still running may or may not have reached Kafka. If a client's `Close`
hangs, it exits 1 after that 1 s. Either way the process has ended within 17 s
of the signal. A second signal exits 1 at once.

`docker stop` kills after 10 s by default; use `docker stop -t 20`.

### Deletion

The owning API publishes the ID and UTC `deleted_at` before local removal.
Overlapping requests may both publish, but only the removal winner returns
204. A publish timeout leaves broker acceptance uncertain. The API keeps
the local item on failure and returns 502.

The same consumer group handles both topics. Each delete attempt has 2 s.
An absent row succeeds, so at-least-once delivery is safe for repeated deletes.
Each delete also records its id in `deleted_todos` (kept forever, no expiry), and
create and delete take a per-id Postgres advisory lock in one transaction, so a
create never inserts a deleted id, whatever the order, restart, replay or
concurrent consumer. Old events need no change; the table is added before use,
so the previous version keeps working.
SQL failures block later fetches during retries with 500 ms to 10 s backoff.
After success the consumer attempts Redis eviction and commits even if
eviction fails. Every commit has 5 s, for creates and deletes, including skips
for malformed or invalid messages. Commit failures are logged and
may cause replay. The two topics are unordered, which the tombstone makes harmless.

### Stopping the consumer

The first SIGTERM or interrupt ends the context that the fetch and the save
use; `README.md` lists what an operator sees.

- **Not saved, not committed.** A message fetched after the signal is dropped. A
  running or retried save is cancelled, also while it waits for the advisory
  lock. Kafka delivers the message again after a restart.
- **Saved, then committed.** The eviction (100 ms) and the commit (5 s) ignore
  the signal, so a stop does not cause an avoidable repeat.
- **10 s for the whole stop.** Ending the context is not enough: `lib/pq` keeps
  reading from a Postgres that has gone silent. A timer then exits with 0, which
  loses nothing because the message is not committed.
- **3 s for closing the clients.** `Reader.Close` waits for the fetch in flight or
  a running group join. The reader's `MaxWait` is 2 s, not the default 10 s, so
  an idle consumer closes in about 1 s and leaves its group. One that does not
  leave keeps its place until the 30 s session timeout.
- **Start-up catches no signal.** Until Redis and Postgres are connected, a signal
  ends the process itself, because connecting can hang.
- **A second signal exits 1 at once,** also straight after the first.

### Due date

`event.Date` accepts a real `YYYY-MM-DD` day, year 0001 or later; the API
returns 400 for anything else. Go also parses year 0000, but Postgres refuses
it, and the consumer would retry that insert forever.

The event's optional `due_date` is stored in a nullable `DATE` column
(migration 000004), and `GET /todos/durable` returns it only for rows that have
one. Older events and rows have none, and an older cached list still reads.
`PUT` and `PATCH` change only the API's memory, so later changes do not reach
the column. PATCH alone accepts `null`, which clears the date there.

Deploy migration 000004, then every consumer, then the API. The new consumer
and API both need the column. An older consumer drops the date, and a replay
does not add it because the insert does nothing for an existing id. Roll back
the API, then the consumer, and keep the column, which the old version ignores;
`make db-migrate down` rolls back all migrations.

## Verification

- `make verify-integration`: buildgate's `verify_command`. Runs against the Postgres, Kafka and Redis sidecars buildgate starts from `docker-compose.yml` (`BG_SERVICE_*`); the sandboxed worker has no Docker, so `make verify`, which starts the stack itself, can't run there.
- Every target runs `TestFunctionComplexity`: at most 25 decision points per function.

## Known deviations

- No function is over the team limit of 25 decision points; `knownOver` in `complexity_test.go` is empty.
- Handlers make their store and cache calls directly; the guide's service type applies only to new logic that combines more than one call.
