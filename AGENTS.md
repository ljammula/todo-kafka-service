# AGENTS.md

A small Go todo API whose writes flow through Kafka into Postgres, with
Redis as cache and idempotency store (`README.md`). Two processes: the API
(`main.go`) and the consumer (`cmd/consumer`). `ARCHITECTURE.md` has the
design, and the README the services, configuration and endpoints.

## Commands

- Setup: none for unit tests beyond Go. Integration tests need the Postgres,
  Kafka and Redis services of `docker-compose.yml`.
- Build: `go build ./...`
- Vet: `go vet ./...`
- Test: `make test` (unit tests, needs nothing)
- Full suite: `make verify` starts the compose stack, runs the integration
  tests and removes the stack; it needs Docker (available on the CI runner).
- The gate: `./scripts/check.sh`. It runs tidy, gofmt, vet, golangci-lint (only
  issues new since `main`), build, `go test -race` with unit coverage of at least
  40%, govulncheck, then `make verify`. It must pass before you finish.

## Rules for a change

From `README.md` and the `Makefile`:

- A function has at most 25 decision points: every target runs
  `TestFunctionComplexity` (`complexity_test.go`). `handleTodos` is listed
  there as a known exception; it may shrink, not grow.
- A migration is the next number in `migrations/`
  (`NNNNNN_description.up.sql` and `.down.sql`, no gaps). Never edit one
  that has shipped.
- Integration tests carry the `integration` build tag and run with `-p 1`:
  packages share one `todos` table.
- `docs/design-guide/go-service.md` is the team design guide: the decisions
  a spec must state and the rules every change follows.

## Engineering standards

Every change meets `docs/design-guide/go-service.md` (this team's rules, which win) and
`docs/engineering-standards.md`. A change that works but breaks them is not done.

## How to work a ticket

Tickets are markdown files in `backlog/`.

1. Read the ticket file, this file, the design guide and the engineering standards. Find the code
   the ticket touches, and the patterns around it, before writing anything.
2. Use the `tdd` skill: write a failing test for each acceptance criterion, see it fail, then make it pass.
3. Use the `before-done` skill before you stop. It includes a self-review against the standards.
4. Never edit `.github/`, `scripts/check.sh`, `.golangci.yml`, `complexity_test.go` or `backlog/`
   files, never lower the coverage threshold, never skip, delete or weaken an existing test. If the
   ticket seems to need one of these, stop and say so in your summary instead.
5. Working a ticket from the Ticket to PR workflow: do not commit, push or open a PR; the workflow does
   that after the gate passes. Asked on a PR (`@claude`): commit and push your fix to that PR's branch
   once `./scripts/check.sh` passes.
6. Finish by writing the summary file named in your instructions:
   what changed, which test covers each acceptance criterion, and anything left open.
