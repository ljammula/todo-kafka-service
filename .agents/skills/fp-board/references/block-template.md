# Block exit template

`Blocked` is an exit ramp, not a workflow step. There is no `Skipped` column (removed in v3.0.0).

## When / who moves cards there

| Where | When | Who |
|---|---|---|
| Blocked | Card needs human action, or waits on another card | Any lane returns status `blocked` or `human-gate` with this comment; the runner moves the card |
| Parked | Card dropped on purpose: out of scope, won't do | A person; the lane proposes it with the 🤷 comment below |

Once moved, the card waits. **A card blocked only on other cards no longer waits for a human:**
the wave planner sweeps `Blocked` at the start of every wave, and any card whose `## Blocked by`
issues have all closed is moved back to `Ready` automatically, with a comment saying what cleared
it. Everything else — credentials, permissions, product decisions — still waits for a person.

That sweep is why the `blocked-by:` line below is mandatory. Before it existed, `Blocked` was
terminal: on 2026-08-20 five cards sat there long after their blockers had merged, because the only
record of what they were waiting for was English prose in a comment nobody re-read.

## Required Block comment template (mandatory on every transition into Blocked)

The lane returns a structured `comment` action on **both the issue and the PR** (if a PR existed when it started) explaining *why* it moved the card and *what it couldn't safely decide*. Exception: a 🙋 merge approval uses one canonical issue request below; the PR links to it without duplicating its machine lines. Format:

```
[<role>] [blocker] 🛑 blocked · <reason emoji> <one-line reason>
Card:        #<N> <title>
PR:          #<P> (if exists)
Reason tag:  <emoji from table below>
Why blocked: <concrete; 1 line — name the specific thing that is missing or wrong>
Evidence:    <the command + output, file:line, or error that shows it — not a paraphrase>
Checked:     <what the bot verified before blocking, so nobody re-checks it — or "-">
What blocks: <what specific external action would change this — credentials, perms, decisions>
Why I (bot) cannot decide:
             <one line explaining the decision the bot refuses to make on its own —
              "involves billing config; this is a customer money decision",
              "requires choosing between two valid auth providers; ambiguous from spec",
              "would drop a Postgres table; destructive, needs human sign-off">
To unblock:  <concrete action the human can take, in their own checklist form>
             [ ] <step 1>
             [ ] <step 2>
Owner:       <who acts next — "board owner", "repo admin", "design" — never "someone">
Move back:   drag this card to Ready after the steps above are done
blocked-by:  <comma-separated issue numbers, or "-" if nothing on this board clears it>
```

One line per field. The header is the comment header of writing-standard.md § 4: `<role>` is
the lane that writes it (`builder` · `qa` · `reviewer` · `collect` · `orchestrator`). The Block
template is the one comment allowed past 8 lines — its fields are what the human and the sweep
need. The reader is a human deciding in ten seconds whether this is theirs: lead with the fact,
show the evidence, name the owner. No narration of what the bot tried in what order. Run the
prose through `humanizer` when installed.

### The `blocked-by:` line is mandatory

Last line of the block, always present, machine-read. It sits alongside the other machine lines the
lanes already emit (`root-cause-hash:`) and follows the
same rule: **prose above for the human, one parseable line below for the loop.**

- `blocked-by: 32, 91` — this card returns to `Ready` the moment both close. The sweep does it.
- `blocked-by: -` — nothing on this board clears it. It waits for a person, and the sweep leaves it
  alone. Use this for every `🔐`, `💳`, `🔑`, `🧑`, `🎨` and `🙋` block; a person's `factory-pack card ready <N>` releases it.

Write the numbers alone. **Never `blocked-by: none — but #26 must merge first`**: a line that says
none and then names an issue is read as *no blocker* by the sweep and as *one blocker* by a human,
and the sweep is the one that acts. That exact shape shipped on a real board and is the reason
`factory-pack-deps.sh` refuses to guess at it.

The same rule governs the issue body's `## Blocked by` section, which is where the sweep looks when
a card has no block comment yet. Bullets of the form `- #N — why`, or a single `- None.` — nothing
else parses.

A card dropped on purpose uses the same template with the header `[<role>] [report] 🤷 dropped ·
<reason>`, replaces `Why blocked` with `Why dropped` and `What blocks` with `Why out of scope`, is
proposed to a person as not planned: the lane returns it with status `human-gate`, and a person parks the card.

## Reason emoji vocabulary

| Emoji | Class                       | Examples                                                                 |
|-------|-----------------------------|--------------------------------------------------------------------------|
| 🔐    | Credentials / secrets       | missing API key, expired token, no test login                            |
| 💳    | Billing / quota             | paid API rate-limit hit, free tier exhausted, requires plan upgrade      |
| 🔑    | Permissions / access        | forge scope denied, org admin required, write access missing                |
| ❓    | Ambiguity / spec gap        | two valid interpretations, AC contradicts PROJECT.md, dependency unclear |
| 🛡    | Safety / destructive        | would drop a table, would push to prod, would rotate live secrets        |
| 🧑    | Human review needed         | unresolved human PR comment, design decision, branding choice            |
| 🤷    | Out-of-scope                | wrong project, deferred to other milestone, manual-only ticket           |
| 📦    | Wrong-place                 | belongs on a different board / repo                                      |
| 🎨    | Pure design                 | no measurable AC; needs design pass first                                |
| 👯    | Duplicate                   | pre-flight: a merged PR already delivers it, or an open PR / card is building it |
| ⏳    | Sequenced                   | pre-flight: an open PR touches the same files — waits on the issue that PR closes |
| 🙋    | Needs you (human-only step) | merge gate exit 7 (merge_policy: a risk category or size — review and merge it, or approve it on the host with `factory-pack approve`) or exit 8: a migration for a DB the robot may not touch, an allowed migrate command failed, a `needs-you:` step in the PR body, `migrations.human_steps` |

## 🙋 Needs you — a command only a human may run

There is no "Needs you" column: the card goes to **Blocked**, tagged 🙋, with the `needs-you`
label on the issue and the PR. Use it whenever the next step is a command the robot must not run
itself — the merge gate's exit 7 (merge_policy routes the merge to a human: review and merge
it yourself, or run `factory-pack approve` on the host (a terminal; recorded in the board's approvals.jsonl) so the next wave merges it) and exit 8 (migrations against a database outside `migrations.allowed_envs`,
an allowed migrate command that failed, a declared human step), or any lane that hits one.

Checklist first: the person sees what to do before why. The why and the evidence fold away.
Merge gate exit 7 (a human merges) has one item: `- [ ] Review and merge PR #<P>
(or run `factory-pack approve` to approve it)`. Include any `needs-you:` commands printed with
that policy hold too: the approval covers those human steps as well as the code.

```
[reviewer] [blocker] 🙋 Your turn on #<N> — <title>
- [ ] Run `<exact command 1, copy-paste ready>` on the **<env>** database
- [ ] <exact command 2, if any>
- [ ] Run `factory-pack approve <card>` on the host
After that approval is recorded for this head, the next wave returns it to Review for verification.

<details><summary>Why, and what I checked</summary>

PR #<P> <one line — e.g. "adds prisma/migrations/0042_add_plan">. <env> isn't in the databases the robot may migrate.
Tests green on <base>@<sha>; migrated <test, staging>.
Evidence: <the gate's `needs-you:` lines, verbatim>
Reason tag: 🙋 needs you · Owner: <board owner | repo admin>
approval-request: <copy the gate's exact JSON here>
blocked-by: -
</details>
```

Example (what the person sees on GitHub):

> **🙋 Your turn on #812 — Add plan column**
> - [ ] Run `npx prisma migrate deploy` on the **live** database
> - [ ] Run `factory-pack approve 812` on the host
>
> After that approval is recorded for this head, the next wave returns it to Review for verification.
> ▸ Why, and what I checked

The `Reason tag:` and `blocked-by: -` lines stay (inside the fold): the planner reads them
(`factory-pack-deps.sh` → `needsYou`, `humanGated`). The issue and the PR get the `needs-you` label.

**The checklist commands are exact.** Copy them from the gate's `needs-you: <command>` lines;
never paraphrase ("run the migration on prod"). A placeholder such as `<your live migrate command>`
means the config has no command for that env — say so in the fold and name the config key
(`migrations.commands.live`).

**Approval request.** Copy the gate's `approval-request:` line verbatim into this
issue comment. It records the full PR head and the exact policy/human steps being
confirmed. The issue must be linked by the PR's closing reference (`Closes #N`).
For a standalone PR, post the canonical request on the PR instead. Keep a single
request location: the PR's status comment links to the issue request and does not
repeat `Reason tag: 🙋` or `approval-request:`. Never edit a request after posting;
post a new one when the code, steps or actual human question changes. Do not
repost the same pending request on every poll or retry. Generic credential or
product blocks without a PR remain manual; nothing automates them.

**Resume.** A person runs `factory-pack approve <card>` (or `--pr <n>`) on the host, at a terminal: it shows
the PR, its head and the scope the request pinned, asks, and appends the decision to the board's private
`approvals.jsonl`. The planner reads that file alone (`factory-pack-approval.py`); the card goes to `resume` only when
the newest entry for the current full head is an approve for the pinned scope; the Reviewer then re-runs the merge gate.
The gate also verifies the current policy and human steps, re-verifies against the base, re-runs allowed migrations,
and rechecks the approval just before merging. Changed code, a later `factory-pack reject`, edited evidence or
unreadable GitHub evidence keep it on hold. A still-failing command also sends it back here. A `done` comment, a label
or a reply never approves. If a PR changes while still Blocked, the planner's `refreshApproval` sends it to Review to
create the new request automatically; it does not mark the new code approved.

**Trust boundary.** Approval is a host-only act: it needs a terminal and writes a file a lane cannot reach, so no
GitHub comment, label or bot account can supply it. A person can still merge a PR manually under the repository's
normal rules.

## Hard rule

**The bot is forbidden from moving any card to Blocked, or dropping it to Done, *without* this full template populated. A 1-line "needs creds" comment is a contract violation and fails Reviewer's thread gate.**
