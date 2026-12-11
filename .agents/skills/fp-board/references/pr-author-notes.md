# PR author notes

Make each changed file understandable from the PR page. Use the
**Purpose / What changed / Why it matters** format in [writing-standard.md](writing-standard.md#author-notes-on-a-pr).
Keep each label to one short sentence. Describe what the file does before its details.

## When to write them

The notes are the PR body's `<!-- fp:notes -->` block. The lane that changes code owns the
refresh for its changed files: it writes the block on the PR's first body (`open_pr`) and rewrites it
in the `edit_pr_body` of every later lane that pushes code, including QA fixes and UI-refine PRs.
It checks that every file in `pr.json`'s file list, or in the diff it just made, has a note.

One entry per changed file. Add a few extra entries only where a reader needs the reason behind
a critical change, naming the file and the function or hunk. Tests explain what behavior they
protect; scripts explain when they run; config and docs explain who follows the changed rule.
Do not edit source files just to add these notes.

## Write them from the diff

1. Take the file list and the diff from `pr.json` and `pr.diff` (a Builder's first pass: from `git diff`
   against the base in `card.json`). Use only paths on the current PR.
2. Draft each note from the file's actual job, not from the PR description.
3. A body from `pr.json` already carries notes: change an entry only when its explanation changed,
   keep entries for files still on the PR, and keep every other byte of the body.

Generated files, vendored files and binary assets still need useful context. Say what
produced or changed them, with only the details you can verify.

## Handoff and review

The Reviewer reads the code before these author explanations. A note by itself is not
a defect finding and must not cause a rebuild or count as approval. A missing or stale note
never causes a rebuild either: the Reviewer writes it in the `fp:notes` block with its own
`edit_pr_body` (fp-review step 7, "Documentation only"), which leaves the reviewed head unchanged. A human question or change
request in a thread still follows the normal review/blocking flow.
Never exempt a whole thread because its first comment carries the author-note marker.
