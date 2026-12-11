# Skill readiness before dispatch

Run `python3 <pack>/scripts/factory-pack-skills-ready.py --root <project> --host
<claude|codex> --cards <cards.json>` before any claims or wave writes (`<pack>`: the pack checkout
`factory-pack` names; a lane runs its installed `.claude/bin` copy). A lane passes
`--cards "$FACTORY_PACK_INPUTS/cards.json"`, the file the host wrote from the issue it read:
a lane never types, quotes or rebuilds that JSON (a body with backticks, quotes or a heredoc marker
broke every hand-built attempt, #81). The cards
array carries number, status, labels and literal issue body; hydrate absent
bodies read-only with the guarded GitHub reader (`--hydrate` does this).
For a worker boundary add `--lane build|qa|review`. Before using a conditional
or custom helper add `--require <exact-name>` to that same command (and `--add-label <label>` to check an
untyped card as the label you propose); repeat when the execution host changes.
A project verifier (`verify-<app>`, [project-verifier.md](../../fp-qa/references/project-verifier.md))
is never required: in the build lane `--require` of one is refused with a `note`, and in QA or
Review a missing one is a `note` (status `skipped`, exit 0), never exit 10.

Load `resolved_path` files from the JSON report. Use only its declared fallback
IDs and source instructions. Exit 10 names missing required skills: return
`status=halted`, detail beginning `skills-readiness:`, preserve card state,
claims, worktrees and approval evidence; the runner holds that card (Blocked, your detail kept) and the
board runs on. Repair the skills, then move the card back.
Exit 64 means malformed input/catalog. For a lane it is a host defect, not a halt: return
`status=blocked`, detail beginning `skills-readiness: host defect`; the runner holds that card
and the board keeps running. Elsewhere, repair it. GitHub read exit 79
keeps its existing halt policy. Verification-readiness remains exit 9.

`REGISTRY` in the installed script owns the executable dependency contract:
label precedence, Build overrides, lane boundaries, conditionals and fallbacks.
`Skills:` outside code fences replaces the Build row and keeps always helpers;
QA-only overrides are additional requests. Empty selection needs no helpers.
Setup uses `--profile setup` for the eight core skills and unconditional union;
a selected chain can be runnable while the setup union is incomplete.

Claude sees project/user `.claude/skills` and enabled, scoped plugin records.
Codex sees `.agents/skills` from the current directory through its owning Git
root, user/active Codex roots, and
authoritative catalog entries. Its core `.claude` direct reads are supported;
helper files in `.claude` alone are not Codex availability. Symlinks are valid
when their target is a readable, nonempty regular `SKILL.md`. A lockfile,
cache directory or another host's install is not evidence. Inside a Codex lane the
operator's `~/.codex/config.toml` is unreadable: its skill activation records come
from the lane's `inputs/skills.json`, which the runner writes on the host.

`--home` isolates home discovery; `--catalog` supplies the enabled active
inventory. Launchers accept `FACTORY_PACK_SKILLS_HOME` and
`FACTORY_PACK_SKILLS_CATALOG`. Catalog entries name exact paths, host and
user/project scope, with project_root for project entries. They grant no
fallback or mutation authority. Read-only checks and dispatch install nothing.
Explicit onboard `fix` retains helper repair and re-resolves files afterward.

Codex native `[[skills.config]]` disabled paths also apply after symlink
resolution. Unsupported activation syntax requires an authoritative active
catalog; only its exact enabled paths may resolve until native syntax is
understood. Discovery and activation follow [Codex skill documentation](https://learn.chatgpt.com/docs/build-skills).

Project `.codex/config.toml` activation depends on trust and configuration
layers. When a scoped project config contains skill activation, provide the
host's effective active catalog; the resolver uses only its exact enabled
paths rather than guessing trust or layer precedence. Ordinary project
configs with no activation leave discovery unchanged. See [Codex project
configuration](https://learn.chatgpt.com/docs/config-file/config-basic).
