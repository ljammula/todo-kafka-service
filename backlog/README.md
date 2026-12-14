# Backlog

One markdown file per ticket, named `T-<number>-<short-name>.md`. Start from `TEMPLATE.md`.

**Status:** `ready` → `in-review` (set on the PR) → `done` (you set it when you merge). Only
`ready` tickets run.

**Plan:** every ticket is planned before any code is written. Plans live in `plans/<ticket id>/`.
`plan: review` stops there for you to read and edit the plan (uncommitted until it is built); the
run prints how to build it. `plan: skip` is for trivial changes.

**Run one:**

- On a Mac: `~/.ticket-to-pr/local/run.sh --agent claude <repo> backlog/T-001-example.md`
- On GitHub Actions: **Actions → Ticket to PR → Run workflow**, or
  `gh workflow run ticket.yml -f ticket=backlog/T-001-example.md -f agent=claude`

**On a project board:** open an issue for the ticket and put `Closes #<issue>` in it. The merge
moves the card to Done.
