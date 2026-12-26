# todo-service

A small Go todo API whose writes flow through Kafka into Postgres, with Redis
as cache and idempotency store. Two processes: the API (`main.go`) and the
consumer (`cmd/consumer`).

## Flow

```text
 client
   |  POST /todos  {"title": ..., "due_date"?: ...}   [Idempotency-Key: k]
   v
+-------------------------- API (main.go) ---------------------------+
|  1. key given?  Redis SET NX idempotency:post-todos:k  (30s)       |
|       taken, done      -> 201 + original todo (Idempotent-Replayed)|
|       taken, in flight -> 409   other title or due_date -> 422     |
|       Redis error      -> 503                                      |
|  2. publish TodoCreated{id,title,created_at,due_date?} -----+      |
|       10s cap; fails -> release key, 502                    |      |
|  3. add to in-memory store, record todo under key (24h)     |      |
|  4. 201 {"id","title","done","due_date"?}  (?: only if set) |      |
+-------------------------------------------------------------|------+
                                                              v
                                               Kafka topic todos.created
                                                              |
+------------------------ consumer (cmd/consumer) ------------|------+
|  5. fetch message  <----------------------------------------+      |
|       malformed or invalid (e.g. bad due_date) -> skip to step 8   |
|  6. INSERT (event's created_at) ON CONFLICT (id) DO NOTHING        |
|       fails -> same message retried (capped backoff), none after   |
|  7. Redis DEL todos:durable:list   (failure only logged)           |
|  8. commit offset                                                  |
+--------------------------------------------------------------------+

 DELETE /todos/{id} on the owning API
   -> look up locally -> publish TodoDeleted{id,deleted_at} to todos.deleted
   -> remove locally -> 204
 Consumer -> DELETE by id in Postgres -> Redis DEL -> commit offset

 client
   |  GET /todos/durable?done=false&limit=100&after=<cursor>
   v
 API -> Postgres: filter done, seek past cursor, order by created_at, id
        LIMIT (limit + 1) -> JSON array and X-Next-Cursor if more rows

 client
   |  GET /todos/durable/stats
   v
 API: Redis GET todos:durable:list          (each Redis call capped at 100ms)
        hit  -> count cached rows
        miss -> Postgres SELECT ... ORDER BY created_at, id
                -> Redis SET todos:durable:list (30s) -> count rows
        Redis error -> read Postgres, no write-back
```

Startup, both processes:

```text
REDIS_ADDR set and PING ok? --no--> exit 1
            | yes
pgstore.New: connect to the already-migrated Postgres database (at most 20 connections per process)
```

Stopping the API, on SIGTERM or Ctrl-C (for the consumer, see
["Stopping the consumer"](#stopping-the-consumer)):

```text
signal before the API listens --> ends at once
signal --> refuse new connections, wait up to 15 s for running requests
             finished in time -> close Postgres, Kafka and Redis (up to 1 s)
                                   closed           -> exit 0
                                   a Close hangs    -> exit 1
             15 s are over    -> cut the connections that are left, exit 1
second signal --> exit 1 at once
```

The process has ended within 17 s of the first signal. `docker stop` kills
after 10 s by default, so give it more: `docker stop -t 20 <container>`.

Apply schema changes separately before starting the service:

```sh
docker compose up -d
make db-migrate up
```

## Stopping the consumer

SIGTERM or an interrupt stops the consumer. A container needs `docker stop -t 20`:
the default kills it after 10 seconds, which can cut a stop short.

| When the signal comes | What happens |
|---|---|
| Still connecting to Redis or Postgres | Ends at once, by the signal |
| Waiting for a message | Closes its clients, exits 0 in about 1 s |
| A save is running, retried or waiting for a lock | Cancels the save, does not commit the message, exits 0 in about 1 s |
| A save just succeeded | Commits the message first (at most 5 s), then exits 0 |
| A second signal | Ends at once, by the signal |

Closing the clients may take 3 s and the whole stop 10 s. When either limit runs
out, the consumer logs `stop takes too long`, exits 0 and leaves its clients
open; the next consumer may then wait up to 30 s before it reads. A message that
was not committed is read again after a restart.

| Exit code | Meaning |
|---|---|
| 0 | Stopped by a signal |
| 1 | Could not start, or could not read from Kafka |
| 143 (SIGTERM), 130 (interrupt) | Ended by the signal itself: during start-up, or by a second signal |

## Services

| Service | Role | Local port | Required by |
|---|---|---|---|
| Postgres 16 | Durable todos (`pgstore`) | 5433 | consumer; API for `/todos/durable` |
| Kafka 3.8 (KRaft) | `todos.created` and `todos.deleted` events | 9094 | consumer; API publishes when set |
| Redis 7.4 | Idempotency keys, full-list cache for stats | 6380 | API and consumer |

## Configuration

| Variable | Used by | Default |
|---|---|---|
| `REDIS_ADDR` | API, consumer | required |
| `TODO_DATABASE_URL` | consumer (required), API (enables `/todos/durable`) | unset |
| `KAFKA_BROKERS` | consumer, API (unset: events not published) | consumer: `localhost:9094` |
| `KAFKA_TOPIC` | API, consumer | `todos.created` |
| `PORT` | API | `8080` |

Both processes use `todos.deleted` alongside the default `todos.created`.
A custom `KAFKA_TOPIC` such as `team` selects `team` and `team.deleted`.
Without `KAFKA_BROKERS`, the API keeps creates and deletes local.

Upgrade all consumers before deploying the new API. Older APIs delete only
locally. Kafka provides no ordering across these topics, so the consumer
remembers every delete in the `deleted_todos` table (migration 000003) and
never inserts a remembered id. A delete consumed before its create, a restart
between them, two consumers handling them at once, or a replay of either event
all leave the todo absent: there is no need to wait before deleting. Apply
migration 000003 before deploying the new consumer.

For due dates, deploy in this order: migration 000004, every consumer, then
the API. Without the migration, a new consumer cannot insert and a new API
cannot read stored todos. An older consumer stores the todo without its date,
and a replay does not add it. Events and rows from before this change have no
date. To roll back, redeploy the old API, then the old consumer, and keep the
column: `make db-migrate down` rolls back all migrations and drops `todos`.

## Endpoints

| Method and path | Behaviour |
|---|---|
| `GET /todos` | This API process's in-memory collection; optional exact `done=true` (completed) or `done=false` (incomplete) filter, other present values return 400 |
| `GET /todos/{id}` | Separate in-memory item lookup; `done` query parameters do not apply collection filtering or validation |
| `GET /todos/summary` | Synchronous counts of this API process's in-memory todos; not a durable or cluster-wide aggregate |
| `POST /todos` | Publish `todos.created`; optional `Idempotency-Key` header (max 255 chars); body max 1 MiB (413), title max 500 characters (400); optional `due_date` must be a real `YYYY-MM-DD` day, year 0001 or later (400) |
| `DELETE /todos/{id}` | Empty ID returns 400. A local miss returns 404 without publishing. Publish failure or timeout (10 s cap) returns 502 and keeps the local todo. Success returns 204 before durable deletion is guaranteed. |
| `PUT`, `PATCH /todos/{id}` | In-memory todos only; PUT and PATCH body max 1 MiB (413), title max 500 characters (400); `due_date` as for `POST`, but PATCH also accepts `null` to clear it |
| `GET /todos/durable` | One page of stored todos in ascending `created_at`, then `id` order |
| `GET /todos/durable/stats` | Counts from the full durable list, cached in Redis for 30 seconds |

`GET /todos/summary` returns integer `total`, `done`, and `open` counts from
the in-memory store snapshot of the API process handling the request. It does
not read Postgres, Redis, Kafka, or another API process.

### GET /todos/durable

The response is a JSON array with `id`, `title`, `done` and `created_at` on each
todo, and `due_date` only on rows that have one. Later `PUT` and `PATCH`
changes do not reach this list. An empty page is `[]`. Without parameters you
get the first 100 rows. Use `done=true` or `done=false` to filter before
applying `limit` (1–100).

For example, request `GET /todos/durable?done=false&limit=25`. If the response
includes `X-Next-Cursor`, copy its opaque value into `after` on the next request.

```http
GET /todos/durable?done=false&limit=25&after=<cursor>
```

Repeat the filter on each request. You can change the page size. The last
page omits the header even when full. Invalid or repeated parameters return
400 naming the parameter. A missing store returns 503, a database timeout
504 and other read failures 500.

Each page reads Postgres directly. New commits after the cursor can appear
on later pages. To see an insert that sorts before the cursor, reread that
range. The API stamps creation time before publishing the event, so rows
can arrive out of order.

## Migrations

Migrations live in `migrations/` as paired
`NNNNNN_description.up.sql` and `.down.sql` files. Add the next version
without gaps; never edit a migration that has shipped. They are embedded in
the `db-migrate` command, so the command does not depend on the current
working directory.

| Command | Behaviour |
|---|---|
| `make db-migrate up` | Apply all pending migrations |
| `make db-migrate down` | Roll back all applied migrations |

Both commands use `TODO_DATABASE_URL`, defaulting to the Postgres address
published by `docker-compose.yml` (`localhost:5433`). `make verify-integration`
applies migrations before running integration tests, including when
Buildgate provides Postgres as a sidecar.

## Verify

| Command | Needs |
|---|---|
| `make test` | nothing (unit tests) |
| `make verify` | Docker; starts and removes the compose stack |
| `make verify-integration` | Postgres, Kafka and Redis already running (`BG_SERVICE_*` or `PG_ADDR`/`KAFKA_BROKERS`/`REDIS_ADDR`); applies migrations and is Buildgate's `verify_command` |

Every target runs `TestFunctionComplexity` (`complexity_test.go`): a function may have at most 25
decision points. `knownOver` there lists any function allowed to stay over the limit (currently none).

## Design guide

`docs/design-guide/go-service.md` is the team's design guide: the decisions a spec must state and the
rules a plan must follow. `.factory.yml` names it (`design_guide: go-service`), so buildgate's spec
drafting and planning read it for every request against this repository. The operator's buildgate
session config must list the folder: `design_guide_dirs: [~/code/todo-kafka-service/docs/design-guide]`.
Service-specific facts the guide relies on are in `ARCHITECTURE.md`.
