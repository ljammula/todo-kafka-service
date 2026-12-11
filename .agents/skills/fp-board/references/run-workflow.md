# factory-pack run — workflow backend contract

The DEFAULT backend (v1.6.0+): used when the active config sets
`"worker_backend": "workflow"` or omits the key. The legacy bash dispatcher
(the pack's `factory-pack-run.sh`, started by `factory-pack run`, see `run.md`) runs only on an explicit
unattended `"worker_backend"` (`claude`, `codex`, `copilot`); this file ONLY changes who dispatches
workers. Lane lifecycles, branch/PR model, comment cadence, Block
templates, halt gates, and done conditions are all inherited from `run.md`
unchanged.

`<pack>` below is the factory-pack checkout's absolute path, which `factory-pack run` names in the
session's first message. This session runs on the host with your login, so its own steps run the
pack's scripts there, never a copy under the project's `.claude/` (a lane can write those); a lane
runs its installed `.claude/bin` scripts.

## Codex runs

`/factory-pack run --codex` uses headless Codex for every lane of every wave,
overriding `worker_backend`. Use it when Claude's remaining usage is low or to try another model.
`--codex --low` / `--codex --high` pick the Codex ladder the same way the tier flags
pick Claude's (flag, else config `model_tier`, else medium); pass it as `--tier`.
A cheap router (`gpt-6-luna`) grades each Ready card low/medium/high, and the lane
`CODEX_LADDERS` table (`scripts/factory_pack/grade.py`) maps tier × grade to `-m <model>`; a card entering past
Ready takes its tier's medium cell. A board's `codex.ladder` replaces cells of that table,
and `codex.grade_model` the router's model. `--codex=<model>`, else optional `codex.model`,
pins one model for every card and skips the router. Defaults: luna for easy and medium cards, gpt-6.1-sol for hard cards (and all but hard on `--high`), gpt-6-astra for hard cards on `--high`; lanes pass `model_reasoning_effort="medium"` unless `codex.reasoning_effort` sets one.
Keep this run choice in each wave and resume command; skip only the Claude usage guard.

**Inside Codex, plain `run` is `--codex`.** Your tool list has no Workflow tool, or
`bash <pack>/scripts/factory-pack-host.sh --config <config-path>` prints `codex` → run as `--codex` (tier flags and
`--codex=<model>` still apply); it counts as explicit `--codex`, Review included.
Say so once, in the first wave report: `🔁 codex host — running as --codex`. Never improvise a Claude workflow wave in Codex.

**Unknown host halts.** Run the host check before preconditions. Exit 65 (no host sign) or
`opencode` (no OpenCode backend yet) halts before any claim, even with no Workflow tool, with one line:
`⛔ unknown host — set FACTORY_PACK_HOST=claude|codex and re-run`. Never guess a backend.

After the same plan and claim steps, launch this command as a background task:
`factory-pack wave codex --cards <claimed-cards.json> [--codex=<model>] --tier <low|medium|high> --output <wave-result.json>`
(the pack's `factory-pack-codex-wave.sh` on the board's approved config; `--codex` is implied).
The helper starts one `factory-pack-codex-lane.sh` per card/lane, cards in parallel,
each advancing Build → QA → Review only after a successful handoff (QA labels skip Build).
Concurrency uses positive `max_workers`, otherwise `max(1, min(16, cpus - 2))`.
Pre-flight/classification and truth-check run inline; there are no Claude sub-agents.
Each lane emits `{status,column,detail}`; the wave returns the same `cards` summary
as the workflow, so reconcile, manifest, board/comments and throttle steps stay the same.
Review is allowed only with explicit `--codex`; the runner merges (`run.md` → "Merge protocol
(the runner's)"): a review lane ends `ready` with the head it reviewed, and the merge step checks
that head and runs the gate. Concurrent merges share the gate's merge mutex. Network and repo/git-dir writes
use the lane launcher's sandbox settings, including an external submodule git dir.

## Required GitHub evidence and a paused run

The orchestrator keeps the host's forge token and reads required evidence with
`<pack>/scripts/factory-pack-github-read.py --kind <shape> -- <gh args>`. Lanes read
no forge: their evidence is the input files the host wrote (run.md → "Lanes have no GitHub access").
Three total attempts means the first attempt plus two retries of that same read;
unrelated successful calls do not reset its failures. Authentication and permission
errors halt the run at once. Do not retry mutations. A call that misses its
`--kind` shape exits 64 for that call only, printing the valid form where there is one;
the third refusal in a row for one kind adds `BLOCKED` (a 404 is never counted), and the
orchestrator stops retrying that read. Fixed-command scripts set `FP_GITHUB_READ_STRICT=1`,
under which every one of these halts.

Exit **79**, a workflow result with `halted: true`, or a failed `--check` ends this
run. Check the helper's `--check` before claims, board/comment writes, each new
lane/wave, and all migration/merge steps. The marker is shared through the main
checkout's `.claude/factory-pack/github-halt.json`, including linked worktrees.
Cancel active workflow agents using local workflow controls (Codex: stop the background wave task); do not launch more
lanes. Already-running agents stop at their next checkpoint; this is not an
instantaneous process-wide kill. Preserve worktrees, claims, card statuses, and
approval evidence. Do not move cards to Done/Blocked or release claims using an
unavailable GitHub API. Report the local saved reason and what remains in flight.

After fixing access or the invalid query, explicitly resume with the helper's
`--resume`. It rechecks the failed read before clearing the marker and archives
the original reason. Failed recovery leaves the pause intact. When the caller's
query was corrected or PR metadata changed, supply its current read explicitly:
`--resume --kind <same-shape> [--meta <fresh-meta.json>] -- <corrected gh read args>`.
The replacement must pass the same evidence validator; the broken saved query
is retained in the archived record. This is a read-only recovery check. An uncertain write
has no automatic recovery probe: inspect the remote outcome first, then archive
the halt record explicitly; never rerun a migration/write as a health check. Then follow normal
run preflight/reconcile, inspect preserved worktrees, and start a fresh wave.
Do not schedule automatic retries of the stopped run.

## Orchestrator delegation contract (NON-NEGOTIABLE, adapted)

The interactive session that runs this backend is the orchestrator. It:
- plans waves, launches them, applies each lane's result with
  `factory-pack lane-result <card> <lane> <result.json>`, and reports to the user between waves.
  The claims, comments, labels, PR writes and card moves are the host's: it performs a lane's
  `actions` (actions.md) and moves a card from the lane's status. The orchestrator adds and moves cards by no forge call of its own.

It does NOT do product work, patch lane skills mid-run, or hold per-card
  build context. Workflow lane agents or explicitly selected Codex workers do all product work.

## Preconditions (before the first wave)

Run the same preconditions as `run.md` §Preconditions, minus PID checks:
1. Config exists and validates against `config-schema.json`. Run
   `python3 <pack>/scripts/factory-pack-verification-ready.py --config <config>`; exit 9
   stops before dispatch until the owning project's verification commands are configured.
   Preserve work; repair setup and restart explicitly, never bounce to Build.
2. Production-merge guard: refuse `base_branch: main` + `human_approves_merge:
   false` when deploy markers exist (same rule as factory-pack-run.sh).
3. Worktree check: if legacy `.worktrees/issue-*` exists, halt for inspection/move
   as described in run.md. Scan only board worktrees under `.claude/worktrees/`;
   when their named branch is gone use `git worktree remove` without force. Preserve
   detached, dirty, locked, unregistered, and unrelated folders.
4. For Claude waves, `node --check` passes on a wrapped copy of
   `<pack>/workflows/factory-pack-wave.js` (the script the wave runs) (catches a broken script before
   burning tokens):
   `{ echo '(async function(){'; sed 's/^export const meta/const meta/' <pack>/workflows/factory-pack-wave.js; echo '})'; } | node --check --input-type=module`
   With `--codex`, instead require `codex` on PATH and `bash -n` on both Codex launcher scripts.
5. Wave marker FIRST, then the legacy check (lock-before-look closes the
   TOCTOU window where both backends pass each other's checks at once):
   a. Atomically create `.claude/factory-pack/inflight/workflow-wave.lock`
      (mkdir -p the directory) containing the config slug and start time:
      `(set -C; printf 'SLUG=%s\nSTARTED=%s\n' <slug> "$(date -u +%FT%TZ)" > <lock>)`.
      Before replacing an existing marker, check `/workflows` and verify the PID
      in `.claude/factory-pack/codex-wave.pid` (plain numeric PID) with `kill -0` plus its process command.
      Only if neither backend has an active wave and no repo-local Codex lane
      remains is the marker stale from a crashed run — replace it.
      Remove the lock when the run ends or stops. The legacy dispatcher
      refuses to start (and halts mid-run) while it exists.
   b. THEN verify no legacy run is active: BOTH
      `pgrep -f 'factory-pack-run.sh'` (the legacy dispatcher idles between
      dispatches with zero workers alive) and
      `pgrep -f 'claude -p .*factory-pack run'` are empty, AND `/workflows`
      shows no running factory-pack-wave, AND no `factory-pack-codex-wave.sh` or
      `factory-pack-codex-lane.sh` process belongs to this repo. If a legacy run is detected,
      remove the lock just created and stop — the legacy run won.
6. Crash-recovery sweep (the workflow backend's equivalent of the legacy
   reaper): with no wave running, strip `bot_identity` from any
   Review/QA/Ready/Building card that still carries it
   (the host's claim release, run.md → "Claim protocol"). A crashed
   orchestrator releases nothing — leaked assignees make the planner skip
   those cards forever and the board silently stops draining.
7. Database reach: for every env in `migrations.allowed_envs` with a command, run its read-only
   `migrations.checks[env]` (e.g. `supabase migration list --db-url …`). A failure halts the run
   with the check's error — a broken URL caught here costs nothing; caught at merge time it
   strands a wave of reviewed PRs. An env with a command and no check: say so once, then go on.
   The URL resolves from the project's `.env`, never the session (config-schema → `migrations`).

## The wave loop

Repeat until a done condition or halt gate fires:

1. **Rate guard** — `factory-pack preflight` runs the pack's `fp_gh_guard_check 200` (factory-pack-gh-guard.sh; `gh api rate_limit` misreports GraphQL) before it reads; if GraphQL remaining < 200, wait for
   reset (same thresholds as run.md). A failing call outranks the reading:
   right after a reset the REST reading has shown 4999 while calls still failed.
   With GraphQL dry, the host's writes go over REST, a separate quota
   (rate-limit-etiquette.md); board moves have no REST route and wait for the reset.
   **Usage guard** (Claude waves only; skip for `--codex`, explicit or host-switched) — `bash <pack>/scripts/factory-pack-usage.sh check --config <config-path>`
   (Claude 5-hour and weekly plan usage; threshold `usage_pause_pct`, default 95):
   - exit 0 → launch.
   - exit 10 (pause) → launch nothing new. A wave already running finishes —
     stopping it mid-lane loses work. Then release claims as usual, post the
     resume note (one line to the user and the run manifest:
     `⏸ paused at <window> <used>% — resets <local time>; remaining: <N> cards; resume: /factory-pack run <slug>`),
     remove the wave lock, and wait for the reset. If a wake tool is available
     (`ScheduleWakeup`, or a `/loop` re-entry), schedule
     `min(3600, resets_at - now + 60)` seconds and chain until the reset; on
     wake re-run the check — trust the reading, not the clock — and continue
     only on exit 0. No wake tool → stop with the note; the user resumes.
   - exit 3 (unknown) → launch, and say once per run why the guard is blind
     (its `reason`). Do not halt a run on a missing signal.

   The signal is the `rate_limits` block Claude Code pipes to the status line —
   the only scriptable source of plan usage (`/usage` is interactive; `ccusage`
   reports tokens and cost, not % of plan). It reaches the script only if the
   user's status-line command records it; add one line after it reads stdin:
   `printf '%s' "$input" | bash <pack>/scripts/factory-pack-usage.sh record`.
   Pro/Max only (API-key sessions have no `rate_limits`); it refreshes on this
   session's own turns. Claude Code's built-in pause at 100% remains the
   backstop — the guard exists so a wave does not start that the limit would
   cut off mid-lane. The unattended dispatcher does not run this guard.
2. **Plan the wave** —
   `factory-pack wave plan` (the pack's `factory-pack-wave-plan.sh` on the board's approved config) →
   Exit 9 is a verification-readiness halt: preserve work and claims, repair the
   owning project's `verify_commands`, then restart explicitly. No GitHub recovery probe,
   rebase, Build bounce, or automatic retry.
   **Skill readiness before any wave writes.** Each selected card's `card.json` (written by the
   host from the planner's cards) holds its number, status, labels and literal body. Keep those
   in a JSON array file. Run `python3 <pack>/scripts/factory-pack-skills-ready.py
   --root <repo-root> --host <claude|codex> --cards <cards.json>` for the actual
   worker host before sweep/resume/refresh/flag/stranded actions or Claim.
   Exit 10 names missing helpers: halt, preserve all state, repair the exact
   visible skill files and restart explicitly. Exit 64 means invalid input.
   Empty selection checks no unused helpers. Repeat with the new host before
   usage fallback; Claude availability never proves Codex availability.
   Pass the card bodies into the wave. Workers recheck their lane before writes
   and activate conditional helpers only after `--require <exact-name>` passes.
   Untyped Ready cards conservatively check bug and feature chains before
   classification. Existing docs/ux/tests/refactor rows keep their chain; check
   any proposed new label chain before writing that label.

   The planner returns `cards`, `sweep`, `resume`, `refreshApproval`, `flag` and `stranded`. **Act on
   `sweep`, `resume`, `refreshApproval`, `flag` and `stranded` BEFORE launching** (run.md → "The wave-start
   sweep"): move every swept card to `Ready` (the host's card move) with a comment naming what cleared
   it, move every `resume` card (a `factory-pack approve` recorded for the current head) to `Review`; `needs-you:done` is display-only. Move `refreshApproval`
   cards to `Review` solely to review the changed head and post a fresh human request;
   clear their stale `needs-you:done` display labels. They have no approval to merge.
   Comment on flagged cards asking for their
   `## Blocked by` line to be fixed, and return every stranded Building card to
   `Ready` (below). Swept, resumed, approval-refresh and stranded cards are NOT in this pass's
   `cards`; they join the next wave.

   **Stranded Building cards.** A card in Building with no assignee between
   waves has no live worker — a stopped or crashed wave left it mid-build. For
   each: find its branch (`bash <pack>/scripts/factory-pack-git-env.sh ls-remote --heads 'issue-<N>-*'`: the
   approved remote, no repository named) and any
   leftover `.claude/worktrees/issue-<N>-build/`. If its HEAD is detached, keep it:
   its commits may have no other ref. Otherwise remove it with `git worktree remove`
   without force. On detached HEAD or removal failure (dirty, locked, or unregistered),
   keep the folder and Building status, report the recovery path, and do not
   redispatch that card until its work is preserved. Otherwise keep the branch and PR,
   move the card to `Ready`, and comment:
   `[orchestrator] [report] ↩️ back to Ready · stranded in Building` / `Did: found no live
   worker` / `✅ Done: card moved to Ready · branch <name> kept` / `Next: builder`
   (writing-standard.md § 4). The next Builder continues on the branch.
   **Builder pre-flight.** No card goes Ready → Building unchecked. The wave's first phase
   (`Pre-flight` in `factory-pack-wave.js`, before `runLane('build')`) runs one cheap sub-agent per
   batch of up to 5 Ready cards: already merged? already in progress (open PR or another card)?
   same files as an open PR? unclear? The orchestrator runs `factory-pack preflight` (the pack's own script, never a copy in the project) once for
   the wave and passes its JSON in the wave args as `preflight`; the sub-agent reads no forge. It judges,
   and returns a blocked result with the Block template for each held or sequenced card, which the
   orchestrator applies (reconcile, below; run.md → "Builder pre-flight"). The summary
   reports those as `preflight:blocked`; `preflight:failed` means pre-flight was blind and the card
   stays in Ready for the next wave. Sequenced cards carry a `blocked-by:` line, so this same sweep
   frees them when the overlapping PR's issue closes.
   Wave width is every card the dependency graph says is free, in flight
   first (Review → QA → Ready), cut to `max_workers` when it is set (0 or
   absent = no cap). `max_workers` is the GitHub-limit valve: step 5 lowers it
   after a wave that hit the hourly limit. If `cards` is empty and
   Building/QA/Review counts are 0 → done. If empty but cards sit in Blocked
   only → report and stop. This is unfinished work, not a completed-run calibration trigger.
3. **Claim** — the host claims each card before it launches (run.md → "Claim protocol"): an
   atomic assignee compare-and-set, verified by a re-read, race lost → the card is skipped. Skipped when
   bot_identity is unset — accepted single-orchestrator risk: without it
   there is no cross-session claim at all, so never run two orchestrators
   (or /loop re-entries) against the same board without bot_identity.
4. **Launch** — With `--codex`, or no Workflow tool, or the host check printing `codex`, use
   "Codex runs" above. The host check printing `claude` uses the Workflow tool; exit 65 or
   `opencode` never reaches Launch (see "Unknown host halts"). Workflow tool with
   `scriptPath: <pack>/workflows/factory-pack-wave.js` (the pack's own, never the project's lane-writable
   `.claude/workflows` copy) and
   `args: { configPath, packDir: <pack>, cards, preflight, humanApprovesMerge, tier }` (`cards` hydrated after the planner: each
   carries `lane` and `labels`, and a `qa` card skips the Builder; the host wrote each card's input files
   to `$FACTORY_PACK_INPUTS` for its lane). Runs in the background; the
   orchestrator stays responsive. `humanApprovesMerge` comes from the config; when false the workflow serializes Review-lane agents (merge-race guard, execution side).
   `tier` is the run's model ladder: `'low'` when the user invoked
   `factory-pack run --low` (haiku/sonnet/opus by card complexity), `'high'`
   for `run --high` (opus for every card), omitted/`'medium'`
   otherwise (sonnet/opus/opus — the default). A `model_tier` key in the
   config sets the default; an explicit flag wins over config. Every lane gets a named model: an
   unclassified card and the reviewer run on opus, never the session model.
5. **Reconcile** (when the run completes) — read the returned `cards`
   summary. If the GitHub helper's `--check` fails, preserve claims and stop. A lane's own `halted`
   arrives as `blocked` (detail `lane halted: ...`): that card is held, the wave and run go on. For verification-readiness (exit 9), repair
   `verify_commands` and restart explicitly; do not invoke GitHub evidence recovery.
   For a GitHub read halt, follow "Required GitHub evidence" above. Otherwise,
   for EVERY card in the wave: for each entry of `lanes[<n>]` in the returned object (the `classify` and
   `preflight` entries included), write that result to a file and run
   `factory-pack lane-result <n> <lane> <file>` on the host, in the order the lanes ran. The host checks and
   performs the result's `actions`, moves the card from its status and releases the claim (idempotent).
   Append one line per card to the run manifest
   `<runs dir>/<date>-<slug>.md` (the board's private folder: `factory-pack-board.py runs-dir`):
   `| #N | <lanesRun> | <finalStatus> | <column> | <detail> |`.
   For each card whose `finalStatus` is `ready`, run `factory-pack merge <n> --head <head>` from
   the host (the card's `head` in the summary): it moves the card Review → Ready → Merging, runs
   the gate and routes its exit; the printed JSON says where the card ended. Exit 9 or 79 from it
   stops the run as above. A card never ends Done any other way.
   Then the GitHub-limit step-down: run `factory-pack wave throttle`. It reads the host's own GraphQL
   reading (never lane text) and writes nothing: `hit: true` (GraphQL at 0) prints `to`, the next width
   (unlimited → 3 → 2 → 1, floor 1), and `apply`, the exact steps: set `max_workers` to `to` in the
   board's config file, then `factory-pack config approve` (a person's step; the next wave starts
   narrower only after it). Raising it again is the owner's call.
6. **Report** — one short block to the user per wave, in the session. Outcome
   first, one line per card that needs a human, then what happens next:

   ```
   Wave 3 · 5 cards → 2 merged · 1 bounced · 1 blocked · 1 failed · usage 5h 62%
     🛡 #15 Blocked 🔐 missing STRIPE_TEST_KEY — owner: owner
     ❌ #18 failed: build lane returned no result — retried next wave
   Next: wave 4 (3 cards)   |   ⏸ paused until 14:05   |   ✅ board drained
   ```
   A throttle hit adds one line: `🐢 GitHub hourly limit hit — next width max_workers 3 → 2: <apply>`.
   Merged and bounced cards are counts, not lines — they need nobody. Every
   `human-gate`/`blocked` card gets its line and its owner: that is the
   human's queue. Never report a card as done that is not on the base branch.
7. **Halt gates** — stop with a report if: 3 consecutive waves made zero
   progress (every card bounced/failed); block-rate exceeds
   `block_rate_alert_pct` of initial Ready; or the user says stop. The halt
   note is four lines: `🛑 halted — <gate>` · the evidence (counts, the cards
   that kept bouncing) · what is left in flight or claimed · `Resume:
   /factory-pack run <slug> [--codex[=<model>]] [--low|--high]` (retain the run's choice) and who must act first.
8. Loop to 1. For unattended cadence, the user may wrap this loop in /loop;
   the orchestrator must still stop at halt gates.

After normal completion, confirm all selected waves and lane tasks have ended,
finish final reconciliation, and release only the `workflow-wave.lock` created
by this host for this run (match its saved slug/start identity). Never remove
a marker owned by another or uncertain run; preserve it and skip calibration.
The read-only adapter never removes markers. Then run the optional adapter in [`calibration.md`](calibration.md).
This is a separate post-run task, after all lane workers and pending selected work
are accounted for. Do not calibrate per wave, on a halt/partial delivery, or from
Done counts or process exit alone. When enabled and eligible, delegate the installed
skill automatically using the helper's scoped brief; check its actual diff before
accepting automatic edits. An unavailable skill/host or an ineligible receipt is
reported as skipped and does not change the completed product work.

## Stop / resume

- Stop: `x` on the run in `/workflows` (or TaskStop), then release assignees
  for in-flight cards and post "stopped mid-flight" comments (same protocol
  as `references/stop.md`). Remove `.claude/factory-pack/inflight/workflow-wave.lock`.
- Codex stop: with GitHub available, run `factory-pack stop`; it validates the wave PID and allows SIGTERM to cancel child lanes before releasing claims. Apply the same claim/comment/lock protocol to ALL selected claimed cards, including queued cards. During a GitHub halt, send SIGTERM only to the verified wave PID, wait for child cancellation, and preserve claims without GitHub writes.
- Resume: just run again — board state is the only state. A workflow stopped
  mid-wave can also be resumed in-session via `resumeFromRunId` (completed
  lane agents return cached results).
- Cards stranded in `Building` (wave stopped after the Builder moved
  Ready → Building) come back by themselves: the next run's crash-recovery
  sweep releases their claim and the planner reports them in `stranded`
  (wave loop step 2). No manual drag.

## Mid-run permission prompts

Lane agents inherit the session allowlist and run in acceptEdits. The session runs on the host, so
`factory-pack` starts it without the project's settings (`--setting-sources user --strict-mcp-config`: a lane
can write `.claude/settings.json`, and its hooks, env and MCP servers would run as you) and passes its own list
(`factory-pack-settings.py rules --session`, the pack's scripts at the pack's path). What a wave needs beyond it,
answer at the prompt or add to your user-level `~/.claude/settings.json` → `permissions.allow`. It holds no
forge write, no push and no bare `git`: on the host, git reads the project's `.git` config and hooks, which a
lane can write, so the session's git is the pack's `factory-pack-git-env.sh` (pinned hooks, fsmonitor, pager,
external diff and textconv; only its allow list of options: no `config`, `push`, `pull`, `init` or global option,
worktrees only under `.claude/worktrees/`, `fetch <branch>` and `ls-remote` only from the approved remote). A lane's
writes are `actions`.

    "Bash(bash <pack>/scripts/factory-pack-git-env.sh:*)",
    "Bash(mkdir:*)", "Bash(pgrep:*)", "Bash(node --check:*)",
    "Bash(factory-pack wave:*)", "Bash(factory-pack stop:*)",
    "Bash(factory-pack preflight:*)",
    "Bash(python3 <pack>/scripts/factory-pack-github-read.py:*)",
    "Bash(<pack>/scripts/factory-pack-github-read.py:*)",
    "Bash(python3 <pack>/scripts/factory-pack-verification-ready.py:*)",
    "Bash(python3 <pack>/scripts/factory-pack-skills-ready.py:*)",
    "Bash(bash <pack>/scripts/factory-pack-usage.sh:*)",
    "Bash(bash <pack>/scripts/factory-pack-host.sh:*)",
    "Bash(python3 <pack>/scripts/factory-pack-settings.py:*)",
    plus the shell glue lane commands are built from ("Bash(echo:*)", "Bash(printf:*)",
    "Bash(cd:*)", "Bash(test:*)": every part of a piped or chained command must be allowed),
    plus your project's test runners (e.g. "Bash(npm test:*)", "Bash(npx playwright:*)").

**Headless sessions** (`factory-pack <verb>` with no terminal) start a plain `claude -p` with no
permission flags, so three things must hold before the first one, or it stops with every command denied:

| Must hold | How |
|---|---|
| The project folder is trusted | Open Claude Code in it once and accept the trust dialog (or `projects["<abs path>"].hasTrustDialogAccepted: true` in `~/.claude.json`). Until then `claude -p` ignores the whole `permissions.allow` list |
| Edits are allowed headless | `"permissions": {"defaultMode": "acceptEdits"}` in `.claude/settings.json`; lane edits happen in `.claude/worktrees/`, which the protected-path rule exempts |
| The allow list, in every form lanes call it | `python3 <pack>/scripts/factory-pack-settings.py headless .claude/settings.json . <the project's toolchain rules, e.g. "Bash(make:*)">`: every installed script by relative and absolute path, plain and through bash/python3 (the list matches command text literally), the lane git commands and shell glue, reads under `.claude/`, the temp folders, `acceptEdits`. Re-run it after an install adds scripts |

`tests/test_run_allowlist.py` fails when the session or a lane calls a `.claude/bin` or `<pack>/scripts`
script this list does not cover. The read helper is listed in both forms for the orchestrator and the host's scripts; no lane prompt calls it.

**Headless runs (`claude -p "/factory-pack run"`).** Supported only where Claude Code may
write the project's `.claude/` folder without a prompt. `.claude/` is a protected path:
the wave lock under `.claude/factory-pack/` (inflight lock, halt and PID files) is prompted
in `default` and `acceptEdits`, denied in `dontAsk`, and no `permissions.allow` rule
(e.g. `Edit(.claude/**)`) pre-approves it. Claude's own git worktrees under
`.claude/worktrees/` are exempt, so lane worktrees need only `Bash(git worktree:*)`.
Pick one:
- Interactive (recommended): start `/factory-pack run` in a terminal session and answer
  the first `.claude/` write prompt with "allow Claude to edit files in this project's
  .claude folder for this session".
- Headless: `claude -p "/factory-pack run" --permission-mode bypassPermissions`, only in
  an isolated container or VM. `--permission-mode acceptEdits` stops at the wave lock.

Merging is NOT in the allowlist, and no lane merges. A Reviewer ends `ready` with the PR head
it reviewed; the orchestrator (step 5 below) then runs `factory-pack merge <card> --head <sha>`
on the host, which runs the merge step of `run.md` → "Merge protocol (the runner's)": the PR
checks, the pack's gate with `merge_policy` and `migrations`, the exit routing and the landing
confirmation. So the first overnight run stalls on no merge prompt, and the policy is
enforced exactly as on the unattended runner (money / auth / destructive schema / over
`auto_max_lines` → held for `factory-pack approve <card>`; live DB → 🙋 needs you).
Pair auto-merge with a non-production `base_branch`.

> **Read this before starting an overnight wave (issue #9).** A card is Done only after the
> merge step ran and confirmed the merge commit is an ancestor of the base branch. A wave
> whose orchestrator never runs `factory-pack merge` builds, tests and reviews cards all night
> and lands **nothing**: every card waits in Review with a `ready` result.
>
> | Intent | Configuration | Who merges | Reviewer's terminal state |
> | --- | --- | --- | --- |
> | Attended | `human_approves_merge: false`, `merge_policy.default: "auto"` | the orchestrator runs `factory-pack merge` per ready card | `ready`; card → Done after the confirmed merge; configured human gates → held 🙋 |
> | Every PR requires human approval through the gate | `merge_policy.default: "human"` | a person runs `factory-pack approve <card>`, then `factory-pack merge` | the gate holds the card (exit 7) until the approval for that head |
> | Legacy human-only switch | `human_approves_merge: true` | nobody until it is off | the merge step holds the card in Review |
>
> Row 1 is the only combination that lands code with nobody watching, and it requires a
> non-production `base_branch` — the run script's production-merge guard refuses to start
> otherwise. A merge-blocked PR goes to held, not back to Review.

### Skill-readiness reconciliation

Exit 10 from a skill check or lane result with detail `skills-readiness:` is a
readiness halt. Stop new dispatch, stop only this runner's active workers,
and preserve claims, inflight records, worktrees, card state and approval
evidence. Repair the exact host-visible skills and restart explicitly. Do not
release claims, bounce a card or enter a retry loop on this halt. Existing
preselection crash recovery remains the discovery step; once missing skills
are known, recovery and wave writes stop.
