# /fp-collect

Finds problems in one project and files them as deduped Backlog cards on its factory-pack. The
board fixes them.

## What It Does

- Reads pluggable sources: **sentry** (unresolved errors), **posthog** (exceptions, failure
  events, rage and dead clicks, slow pages, survey themes, tracking gaps), **github** (open issues
  not on the board, adopted rather than copied), **prs** (recurring problems across merged PRs and
  their human, bot and fp-review comments) and **architecture** (read-only refactor finder).
- Checks every candidate with one fresh verifier: is it real, still happening, already fixed, or a
  duplicate. Unclear ones are filed with `needs-triage`, never silently dropped.
- Reports a source it cannot reach as `unavailable`, never `empty`: the Sentry and PostHog
  fetchers print `{"status":"unavailable","error":…}` and exit 2.
- Returns `collect_file` actions; the runner files them, always into the
  holding column. Nothing reaches `Ready` until `factory-pack lint` says so.

## Usage

| Command | Does |
|---|---|
| `/fp-collect` | every source enabled in the config |
| `/fp-collect sentry` | one source (or several) |
| `--since 30d` / `--since 2026-09-01` | window, default 14 days |
| `--yes` | file without the confirm step |

Dry-run is the default: you see what would be filed, then confirm.

## Setup

`/factory-pack onboard` sets up the `collect` block per project: it detects Sentry and PostHog,
asks which sources to enable, writes IDs and hosts to the config, and tests each connection
read-only. Secrets stay in `.env`: `SENTRY_AUTH_TOKEN` (scopes `event:read project:read`),
`POSTHOG_PERSONAL_API_KEY` (`query:read`, `error_tracking:read`).

## Install

Ships in the factory-pack pack under `skills/fp-collect/`; `install.sh` copies it to
`.claude/skills/fp-collect/`. Needs a factory-pack config, the GitHub CLI, `jq` and Python 3 (stdlib only).

Tests: `bash tests/test-collect-file.sh` · `bash tests/test-collect-fetchers.sh` ·
`bash tests/test-collect-baseline.sh` · `python3 tests/test_collect_baseline.py` (offline, all in
`tests/run-safety.sh`). The baseline suites replay the canned Sentry, PostHog and PR payloads in
`tests/fixtures/collect/`: fingerprint dedupe, ticket-format checks, the dry run, unreachable
sources.

Evals: the four `collect-*` cases in [`evals/`](../../evals/README.md) run the skill on a model
(paid, not in CI): Sentry verdicts, duplicate, PostHog gap, PR pattern.
