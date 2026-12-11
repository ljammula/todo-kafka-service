# todo-service: project overview

A small Go todo API: writes go through Kafka into Postgres; Redis is cache and idempotency store (README.md).

## Stack
| Item | Value (go.mod, docker-compose.yml) |
|---|---|
| Language | Go 1.26.3, module `todo-service` |
| Deps | golang-migrate v4.20.1, lib/pq v1.10.9, go-redis v9.22.0, segmentio/kafka-go v0.4.47 |
| Services | Postgres 16.4 (:5433), Kafka 3.8.0 KRaft (:9094), Redis 7.4 (:6380) |

## Processes and entry points
| Process | Entry |
|---|---|
| API | `main.go` (package `main`; also `id.go`, `idempotency.go`, `kafka.go`, `publisher.go`, `summary.go`) |
| Consumer (`todos.created` into Postgres) | `cmd/consumer/main.go` |
| Migration CLI | `cmd/db-migrate/main.go` |

## Layout
| Path | Contents |
|---|---|
| `pgstore/` | Postgres access (`pgstore.go`, `pgstore_test.go`) |
| `cache/` | Redis read-through cache for the durable list |
| `event/` | `TodoCreated` event type |
| `internal/dbmigrate/` | golang-migrate wrapper |
| `migrations/` | Embedded SQL migrations (`embed.go`) |
| `spec/` | `spec.md`, `contract.md`, `tickets/` |
| `docs/design-guide/go-service.md` | Team design guide |
| `complexity_test.go`, `integration_test.go` | Complexity gate; integration tests |

## Commands (Makefile, AGENTS.md)
| Purpose | Command |
|---|---|
| Build | `go build ./...` |
| Vet | `go vet ./...` |
| Unit test | `make test` (`go test ./...`, needs nothing) |
| Integration (services already running) | `make verify-integration` (the `verify_command` in `.factory.yml`) |
| Integration (starts compose, needs Docker) | `make verify` |
| Migrate up / down | `make db-migrate up` / `make db-migrate down` |
| Local services | `docker compose up -d` |

Integration env: `BG_SERVICE_*` or `PG_ADDR`, `KAFKA_BROKERS`, `REDIS_ADDR`; `TODO_DATABASE_URL` defaults to `postgres://todo:todo@localhost:5433/todo?sslmode=disable`.

## Data
| Rule | Detail |
|---|---|
| Folder | `migrations/`, pairs `NNNNNN_description.up.sql` + `.down.sql` |
| Numbering | Next number, no gaps; never edit a shipped migration |
| Existing | `000001_create_todos` (table `todos`), `000002_add_todos_created_at` (adds `created_at TIMESTAMPTZ`) |
| Insert | Consumer: `ON CONFLICT (id) DO NOTHING` (at-least-once) |
| Redis keys | `todos:durable:list` (30s TTL), `idempotency:post-todos:<key>` (30s claim, 24h result) |

## HTTP endpoints (main.go routes, README.md)
| Route | Behaviour |
|---|---|
| `GET /healthz` | Health |
| `GET /todos` | In-memory list; optional `done=true|false`, other values 400 |
| `GET /todos/{id}` | In-memory item |
| `GET /todos/summary` | In-memory `total`, `done`, `open` counts |
| `POST /todos` | Publish to Kafka; optional `Idempotency-Key` (max 255) |
| `PUT, PATCH, DELETE /todos/{id}` | In-memory only |
| `GET /todos/durable` | Postgres list, Redis-cached 30s |
| `GET /todos/durable/stats` | Registered in main.go; not described in README |

Config env: `REDIS_ADDR` (required), `TODO_DATABASE_URL`, `KAFKA_BROKERS`, `KAFKA_TOPIC` (default `todos.created`), `PORT` (default 8080).

## Constraints for a builder
| Constraint | Source |
|---|---|
| Max 25 decision points per function (`TestFunctionComplexity`); `handleTodos` is a known exception, may shrink not grow | AGENTS.md, complexity_test.go |
| Integration tests use build tag `integration` and run `go test -p 1 -tags=integration ./...` (shared `todos` table) | AGENTS.md, Makefile |
| Migrations: next number, no gaps, no edits to shipped ones | AGENTS.md |
| Design guide: `docs/design-guide/go-service.md` (`design_guide: go-service` in `.factory.yml`) | AGENTS.md, README.md |
| New dependencies are interfaces declared in package `main` (`DurableLister`, `EventPublisher`, `IdempotencyStore`); no service package | ARCHITECTURE.md |
| In-memory todos are per API process, not durable | ARCHITECTURE.md |
