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
