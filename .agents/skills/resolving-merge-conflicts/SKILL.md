---
name: resolving-merge-conflicts
description: Resolve an in-progress git merge or rebase conflict by keeping both sides' intent, then prove it with the repository's checks. Use when git reports conflicts (unmerged paths) on a branch you own, for example after the merge gate sends a card back for a rebase. Never on a branch you are reviewing.
---

# Resolving merge conflicts

The finish line is **the repository's verification passing on the merged
tree**, not an empty conflict list. Files git merged without a marker can
still be wrong when both sides changed a shared interface.

## 1. Know what you are merging

```bash
git status                      # merge or rebase in progress? which paths are unmerged?
git diff --name-only --diff-filter=U
git log --oneline --left-right HEAD...MERGE_HEAD 2>/dev/null || git log --oneline -20
```

For each side, read what it was for: the commits touching each conflicted
file (`git log --oneline <base>..<side> -- <file>`), and the ticket or PR they
belong to. Write one line per side: "ours adds X", "theirs renames Y".

## 2. Resolve each hunk by intent

| Situation | Resolution |
|---|---|
| Both sides add different things | Keep both, in an order that compiles and reads well |
| One side renames or moves, the other edits | Apply the edit at the new name or place |
| Both change the same line for different reasons | Write the line that does both; if they contradict, stop (step 4) |
| A generated file (lockfile, snapshot, generated code) | Take either side, then regenerate it with the tool that owns it (`npm install`, `go mod tidy`, the generator). Never hand-merge it |
| One side deletes code the other changed | Find out why it was deleted; keep the deletion only if the change is no longer needed or lives elsewhere now |

Never take one side of a whole file (`-X ours`, `-X theirs`,
`git checkout --ours/--theirs <file>`) and never delete a side's change to make
a marker go away.

## 3. Check the merged tree, not just the hunks

1. No markers left: `git diff --check` and a search for `<<<<<<<`, `=======`, `>>>>>>>`.
2. Look again at files that merged cleanly but touch the same interface as a
   conflict (callers of a renamed function, users of a changed type).
3. Run the repository's documented checks (its `AGENTS.md`, `CLAUDE.md`,
   `Makefile` or `package.json`; on a board card, the project's
   `verify_commands`): build or typecheck, lint, tests.
4. A failure is fixed in the merge, never by editing or skipping a check.

Then finish the operation (`git add` the resolved paths and
`git merge --continue` or `git rebase --continue`) and push only to the branch
you own; after a rebase use `git push --force-with-lease`, never `--force`.

## 4. Stop instead of guessing

Stop, leave the operation in progress or abort it (`git merge --abort`,
`git rebase --abort`), and report when:

- the two sides want different behaviour and nothing in the tickets decides it;
- resolving needs a product or design decision;
- the checks still fail after a resolution you believe is right.

The report names each conflicted file, both sides' intent in one line each,
and the question that needs an answer.
