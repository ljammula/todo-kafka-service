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
- Full suite: `make verify-integration`, against services that are already
  running (`BG_SERVICE_*`, or `PG_ADDR`, `KAFKA_BROKERS` and `REDIS_ADDR`).
  It is the `verify_command` in `.factory.yml`.
- `make verify` starts and removes the compose stack itself; it needs Docker.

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
  a spec must state and the rules a plan must follow.

<!-- factory-pack:begin v4.0.0 (managed; edits inside are overwritten on upgrade) -->
## Factory Pack

Board: Backlog · Ready · Building · QA · Review · Blocked · Done. Labels route: `qa` skips Building · `bug`, `feature`, none → built first.

| When | Use | NEVER |
|---|---|---|
| Set up / repair the board | `/factory-pack onboard` | DON'T hand-edit config mid-run |
| Check tickets before a run | `/factory-pack lint` | NEVER run with AC-less tickets |
| Drain the board | `/factory-pack run` | NEVER build, test or merge from the orchestrator |
| Board state / halt | `/factory-pack status` · `/factory-pack stop` | |
| Build one ticket | `/fp-build` | NEVER build outside the card's worktree |
| QA a branch, or a live URL alone | `/fp-qa` · `/fp-qa <url>` | NEVER mark QA pass without evidence |
| Review a PR, merge | `/fp-review` | Never merge from a lane: it ends `ready` and the runner merges |
| File bugs from Sentry, PostHog, PRs | `/fp-collect` | DON'T file without a verifier pass |
| UI polish | `/ui-refine-loop` (human runs it) | board NEVER runs it |
| Diagram / explainer page | `/visual` | |
| Commit, pull, push this branch | `/git-sync` | NEVER force push or rebase shared history |

| Rule | Value |
|---|---|
| Config | `.claude/factory-pack/configs/<slug>.json` |
| Isolation | 1 card · 1 worktree · 1 branch |
| Merge | auto for normal changes · money, auth, destructive schema (DROP/TRUNCATE/RENAME), CI, deploy, infra, dependencies, a deleted, renamed or weakened test, test-runner config or the Makefile, agent config → human · PR > 400 changed lines → human |
| Migrations | additive → robot migrates allowed DBs only · live DB ALWAYS → 🙋 needs you |
| Blocked card | block-template comment · last line `blocked-by:` · 🙋 = needs you |
| Secrets | NEVER read `.env`; key names via `.claude/bin/factory-pack-env-check.sh` |

## Writing (factory-pack)

| Thing | Format → `.claude/skills/fp-board/references/writing-standard.md` |
|---|---|
| Commit, PR title | `<emoji> [type] scope: subject` + short bullets · ✨ feat 🐛 fix 🔧 chore ♻️ refactor 🧪 test 📝 docs |
| PR body | blocks: status · Problem · Solution · AC + proof · history · Before\|After · Risk — returned in `open_pr` / `edit_pr_body` |
| Ticket | Problem · Context · Fix · AC · Risk · Blocked by → `docs/agents/issue-tracker.md` |
| Comment | `[role] [label] status` · Did · ✅ Done · ❌ Not done · Next · ≤ 8 lines |
| PR author notes | file + critical inline review comments: Purpose · What changed · Why it matters → `pr-author-notes.md` |

- NEVER chain steps with arrows. One step per line, lettered under Where.
- NEVER link screenshots. Embed a raw URL pinned to a sha.
- DON'T repeat file lists in status comments. DON'T write "Not verified" or "Next" in a PR body.
<!-- factory-pack:end -->
