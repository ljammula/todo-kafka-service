---
name: testing-strategy
description: Decide what a change is worth testing and what to skip, per component type (API endpoints, data paths, frontend, desktop shell, infra). Use when a ticket leaves coverage scope open or a QA pass judges whether coverage is enough. It judges coverage only; the localisation ladder picks the test layer.
---

# Testing strategy

Answer one question: **which behaviours of this change must a test pin, and
which are not worth a test?** Placement (unit, integration, e2e) is decided by
the localisation ladder in the lane's preamble, never here. Mechanics come from
`vitest`, `playwright-best-practices` or the repository's own runner.

## 1. List the behaviours, not the files

From the ticket's acceptance criteria and the diff, write the behaviours the
change adds or alters, one line each, in the user's or caller's terms:
"a completed todo stays completed after reload", not "`toggle()` sets a flag".
Every acceptance criterion maps to at least one behaviour. A behaviour no
criterion asks for and no caller can observe is not covered.

## 2. Coverage by component type

| Component | Must pin | Usually skip |
|---|---|---|
| HTTP API endpoint | Each status the contract promises (success, validation error, not found, conflict), the response body shape, idempotency where claimed, persistence (a write is readable afterwards) | Framework routing itself; the same validation re-tested through every endpoint |
| Data path (store, repository, migration) | Round trip of every field, ordering and filtering the callers rely on, behaviour on empty and on the missing row, a migration on a copy of real-shaped data | ORM or driver internals; getters with no logic |
| Domain logic (pure functions, reducers, state machines) | Every branch the acceptance criteria name; boundaries (empty, one, many, max); invalid input | Restating the implementation's arithmetic |
| Frontend screen or component | What the user sees and can do: render with real-shaped data, empty state, error state, loading state, each interaction in the criteria, keyboard reach for those interactions | Styling details a screenshot review covers; third-party component internals |
| User journey across layers | One end-to-end path per acceptance criterion a user can observe, against the real server, including the reload-or-restart that proves persistence | Re-testing every validation rule end to end; it belongs lower |
| Desktop shell (Electron and similar) | The app starts, loads the UI, reaches the API it is configured for, survives a restart with data intact; any native menu or shortcut the criteria name | Chromium behaviour; packaging, unless the ticket is about packaging |
| Infra, build and CI config | That the command the repository documents still runs green | Asserting file contents of config |
| Scripts used once | Nothing, unless they move or delete data | |

## 3. What a covering test must also show

- **Red for the right reason.** Against the unfixed code it fails on the
  behaviour, not on a timeout, a missing selector or an import error.
- **One reason to fail.** A test asserting five behaviours is five tests.
- **Stable.** No sleeps, no order dependence between tests, no shared mutable
  fixtures, no reliance on wall-clock time without a fake clock, a unique port
  or data directory per run.
- **Survives a refactor.** It reads public behaviour (a response, the screen,
  a stored row through the public API), never a private field.

## 4. Enough, or not

Coverage is enough when every behaviour from step 1 has a test that meets
step 3, and every "usually skip" you did skip is one you could defend in a
sentence. Report it as a table: behaviour, test (file and name), layer. A
behaviour with no test is a gap: name it, do not hide it in a percentage.
