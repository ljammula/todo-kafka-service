# UX review of the running app (Tester)

A factory-pack addition to the Tester lane. The AC tests prove the change does
what the ticket says; this walk proves a person can actually use it. It runs
after the AC tests (run.md → Tester step 5a) on every card whose diff changes
what a user sees: screens, components, styles, copy, the desktop shell. A card
with no UI change records `UX review: n/a (no user-visible change)` and skips it.

## 1. Run the real app

| Step | How |
|---|---|
| Start it | The command the repository documents for running the app (`AGENTS.md`, `CLAUDE.md`, `README.md`, `package.json` scripts), else `refine.dev_command` from the board config. Use a free port and a fresh data directory, never a shared one |
| Real backend | Point the UI at the real server the repository runs locally. Mocked responses are only for the error states in step 2 |
| Ready | Wait for `refine.ready_path` (or the app's health endpoint) to answer before the first page load; give up after 90 s and Block with the start log |
| Stop | Stop every process you started, also on failure |

Always review this card's branch. `target.url` is the project's live or shared
preview site, which does not contain the change; use it only when it is a
preview built from this PR's head (the PR names it).

## 2. Walk it as a user

Drive it with Playwright (the project's installed copy; see
`playwright-best-practices`). For each acceptance criterion, do what a person
would do from the first screen, at desktop 1920×1080 and mobile 375×667:

| Check | Pass when |
|---|---|
| The journey | Every AC is reachable from the app's entry screen without typing a URL, and each step gives visible feedback |
| States | The screens the change touches have a clear empty state, a loading state that does not flash or jump the layout, and an error state with a way forward (simulate the error with `page.route` returning 500, or by stopping the server) |
| Input | Leading/trailing spaces, an empty submit, a very long value and a double submit behave sensibly; nothing is lost on a failed save |
| Keyboard | Tab reaches every control the AC uses in visual order, focus is visible, Enter submits, Escape cancels an edit |
| Names | Every control the AC uses is found by `getByRole` with an accessible name; images that carry meaning have alt text |
| Layout | No clipped, overlapping or overflowing text at 375 px; touch targets about 44 px; dark mode too when the app supports it |
| Persistence | Whatever the AC says is saved survives a reload (and an app restart for a desktop shell) |
| Console | No uncaught errors and no failed requests (`page.on('console')`, `page.on('requestfailed')`) during the walk |
| Automated a11y | When `@axe-core/playwright` is installed, no serious or critical violations on the touched screens |

A desktop shell in the repository (Electron, Tauri): launch it the way its
tests do (Playwright `_electron.launch` for Electron) and walk each AC once at
the window's default size, including a restart for persistence.

Save a screenshot per finding next to the AC evidence
(`docs/factory-pack/runs/issue-<N>-qa-v<V>/ux-<short-name>-<viewport>.png`).

## 3. Route each finding

| Finding | What happens |
|---|---|
| It breaks an acceptance criterion (the journey cannot be completed, data is lost, an AC screen errors) | Treat it as a failed AC: Tester step 7 (Fail), with the screenshot |
| A real problem outside the ACs (a missing empty or error state, an unreachable control, a serious a11y violation, a console error, a double submit) | A `file_issue` action: `title` the bare problem, `body` in the ticket format (with the folded 12-row `## Evidence` table of writing-standard.md §3, and `ux` in its `## Board summary`), `fingerprint` `custom\|ux\|<route>\|<check>`. The runner dedupes by fingerprint; the issue is held until a person releases it. The card stays on its way to Review. At most three per pass: the rest go in the handoff |
| A nit (spacing, copy tone) | Handoff only |

Never bounce a card to Build for something its ACs do not ask for.

## 4. Report

Add to the `[qa] [report]` comment, after the AC results:

```
UX review: <n> checks · <k> findings
| Finding | Severity | Route | Evidence |
|---|---|---|---|
| Empty list shows nothing | should fix | #123 | ux-empty-desktop.png |
```

`n/a` with its reason when skipped; `blocked` with the reason when the app
would not start (that is a Block, not a pass).
