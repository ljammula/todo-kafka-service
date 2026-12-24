---
id: T-901
title: Say whether an event type is one of ours
type: feature
status: in-review
plan: skip
size: easy
---

A trial of the runner; its PR is closed unmerged.

## Acceptance criteria
- [ ] `event.Known(eventType string) bool` in package `event` answers true for each event type the package defines and false for any
      other string, the empty one included.
- [ ] A table test covers both answers.

## How we'll know it worked
The new test fails without the function.

## Out of scope
Using it anywhere.
