# /git-sync

Commits the working tree, pulls the current branch and hands it over for publishing in one pass, then says what it did.

## What It Does

- **One change, one commit.** Groups the diff into logical changes and stages each by path. Never `git add -A`.
- **Writes the host's commit format** when the repo's `AGENTS.md`, `CLAUDE.md` or `CONTRIBUTING.md` defines one; otherwise the factory-pack [writing standard](../fp-board/references/writing-standard.md).
- **Refuses secrets.** A `.env*`, key or credential file stops the run with a warning.
- **Gates Supabase changes.** Schema edits need a migration file; advisors and `migration list --local` run when the CLI is up. Defers to the `supabase` skill when it is installed.
- **Merges, never rebases.** `git pull --no-rebase`; conflicts are resolved hunk by hunk, then the host's fast checks run before the merge is concluded.
- **Never pushes itself.** A board lane returns a `push` action; the runner checks and performs it. In an interactive session it stops after the commit and the pull. The default or a protected branch is never published.

## When To Use It

- At the end of a piece of work, to get it committed and onto the remote.
- When your branch is behind and you want it caught up and pushed.

## Install

Ships in the factory-pack pack as a secondary skill. `install.sh` copies `skills/git-sync/` to `.claude/skills/git-sync/`. Needs `git`; uses the GitHub CLI and the Supabase CLI when present.
