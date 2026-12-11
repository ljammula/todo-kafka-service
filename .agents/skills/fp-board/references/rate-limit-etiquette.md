# Forge rate limits (the runner's)

A lane makes no forge call: it reads input files and returns `actions` ([actions.md](actions.md)). There is no quota for a lane to spend, guard or report, and no lane budget. Everything here is the runner's and the attended orchestrator's: the runner's reads, the outbox's performs, the board mirror. The board itself is a local SQLite store: a card move, `card list` or a status read is a store operation and costs no GitHub call. Only the optional Projects mirror (`mirror.projects`) spends the points below.

## Price list

GraphQL is charged in points, not requests: a query's cost is the nodes it
*could* return, so one nested connection multiplies. Measured 2026-10-04 with
`rateLimit(dryRun:true){cost}` on a 131-card board, when a 3-card wave spent
~2,850 of 5,000 points (~950 a card) and the board stalled an hour:

| Call | GraphQL points |
|---|---|
| project item list | 101 per 100 cards — **~203** on that board |
| project field list | **101** (it fetches 100 items it never prints) |
| project view | 2 |
| issue view · PR view · PR list · review-thread query | 1 |
| issue comment · PR comment · issue edit · PR ready | ~2 (lookup + mutation) |
| mirror: card move (`mirror.projects` only) | 1 (3 the first time an issue is seen) |
| mirror: card status · items (`mirror.projects` only) | 1 · ~1 per 100 cards |
| `factory-pack card add\|ready\|park\|list`, `factory-pack status` | 0 — the local store |
| REST calls | 0 — the separate 5,000/hr core bucket |

The rules that follow from it:

- **Cards live in the local store.** With `mirror.projects` on, the mirror writes go through the runner's card helper,
  which caches the project, Status field and option ids and each issue's
  item id. The project listings belong to onboarding.
- **REST for everything REST can do** (comments, labels, issue and PR reads, PR files, CI, finding a PR
  by branch, closing an issue). Review threads (`isResolved`) and draft → ready have no REST form;
  they stay GraphQL at 1–2 points each.
- **One read per decision.** A `sleep` loop around a read spends a point every turn of the loop.
- **Reads before a burst.** Before reading or resolving threads, or on a final verification, the runner
  checks GraphQL's own `rateLimit` (the REST reading misreports it) and sleeps to the reset when
  remaining is below 200.
- **Backoff.** A 403 or a body naming a secondary rate limit is not retried at once: wait 60 s, then
  check at the stricter threshold 500.
- **A mirror move's exit code is trusted.** The card helper re-reads stale ids and retries once; a second failure
  is a halt, never a re-query of the whole board.
- **Outbox performs** are the runner's writes: it spends one row at a time, checks the saved halt record
  before each, and never replays a mutation whose response was lost; it reconciles the row by key first.

Dispatcher-side guard: `factory-pack-run.sh::gh_rate_guard` pauses before the next tick.
