---
name: fp-board
description: GitHub-Project-driven autonomous pipeline. Five verbs — onboard, lint, status, run, stop — that take a Project board from empty to drained across Build → QA → Review → Done lanes (labels qa · bug · feature route each card), with graceful shutdown / resume. Use when the user says "factory-pack", "/factory-pack", "drain my GitHub project", "set up the autonomous loop", "kick off the headless build/QA pipeline", or "stop factory-pack".
user-invocable: false
---

# factory-pack — autonomous GitHub Project pipeline

## Five verbs

| Verb | Where | What it does |
|---|---|---|
| `factory-pack onboard` | interactive | one-time setup wizard; writes `.claude/factory-pack/configs/<slug>.json` |
| `factory-pack lint` | interactive | walks active-pipeline issues, flags vague ACs, runs pre-flight readiness |
| `factory-pack status` | interactive (read-only) | snapshot of active config, column counts, in-flight workers |
| `factory-pack run` | in-session (default) | the autonomous loop: waves of the `factory-pack-wave` dynamic workflow, run from this session (`worker_backend: "claude"`, `"codex"` or `"copilot"` opts into the unattended runner, the pack's `factory-pack-run.sh` started by `factory-pack run`, with Claude Code, headless Codex or Copilot CLI lanes). Also the resume command — state lives on the board, not in process memory. Accepts a model-tier flag: `--low` (haiku/sonnet/opus ladder), default = medium (sonnet/opus/opus), `--high` (opus for every card). `--codex [--low|--high]` overrides the backend for every lane with the matching Codex GPT ladder; `--codex=<model>` or `codex.model` pins one model for every card (see `references/run-workflow.md`). A host with no Workflow tool (a Codex session) runs as `--codex` by itself. |
| `factory-pack stop` | interactive | graceful shutdown: posts "stopped mid-flight" comments on every in-flight issue + PR, releases assignee mutexes, kills workers + dispatcher. Next `factory-pack run` resumes. |

If invoked with no verb, ask which one.

In Codex the skill is not a slash command: it is `$factory-pack <verb>`, found in `.agents/skills/`.

## Routing

| If user says | Load |
|---|---|
| `factory-pack onboard ...` | `references/onboard.md` |
| `factory-pack lint ...` | `references/lint.md` |
| `factory-pack status ...` | `references/status.md` |
| `factory-pack run --codex[=<model>] ...`, or any `run` from a host with no Workflow tool (overrides any configured backend) | `references/run-workflow.md` → "Codex runs" |
| `factory-pack run ...` (default — `worker_backend` unset or `"workflow"`) | `references/run-workflow.md` (lane lifecycles still come from `references/run.md`) |
| `factory-pack run ...` with config `worker_backend: "claude"`, `"codex"` or `"copilot"` (the unattended runner, explicit opt-in) | `references/run.md` |
| `factory-pack stop ...` / "stop the run" / "pause the loop" / "kill factory-pack" | `references/stop.md` |
| "resume" / "pick up where I left off" / "restart after stop" | `references/stop.md` (resume = run; no separate verb) |
| Anything about Blocked exits, 🙋 needs you, or dropping a card | `references/block-template.md` |
| Optional learning after a successfully completed run | `references/calibration.md` (external installed skill; bounded receipt; explicit existing-skill edit paths) |
| Config structure questions | `references/config-schema.json` |
| What a lane reads and returns (input files, `actions`, the result) | `references/actions.md` |
| The runner's forge budget and rate-limit recovery | `references/rate-limit-etiquette.md` |

## Orchestrator vs worker — the cardinal rule

factory-pack is an **autonomous trader**. The interactive Claude session that invokes any of the five verbs is an **orchestrator**, not a worker. The orchestrator:

- Validates preconditions, then dispatches per the config's `worker_backend`: `"workflow"` (default) → stay in-session and run the wave loop in `references/run-workflow.md` (launch workflow, reconcile, repeat); `"claude"`, `"codex"` or `"copilot"` (explicit opt-in only) → `factory-pack run` (the pack's own runner, never a project copy), report PID + log path, exit. Explicit `--codex` overrides either backend with headless Codex waves; so does a host with no Workflow tool, or `bash .claude/bin/factory-pack-host.sh` printing `codex`. The orchestrator never does product work itself.
- Delegates all build / QA / review work to workers — workflow lane agents (workflow backend), or headless lanes in the pack's box (the `claude`, `codex` and `copilot` backends, or an explicit `--codex`).
- Must NOT do product work itself, must NOT patch the dispatcher mid-run, must NOT wait for workers, must NOT hold context for multi-card progress.

If anything goes wrong during a run, the orchestrator captures the symptom and reports back — it does not silently expand the task into a fix. See `references/run.md` "Orchestrator delegation contract" for the full rule.
