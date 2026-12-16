---
id: T-005
title: Skip consumed events with an empty id or title
type: bug
status: in-review
plan: auto
---

## Context
`cmd/consumer/loop.go:56-67` skips only messages that fail to parse. A message `{}` or `null` parses, and
`AddWithID(evt.ID, evt.Title, ...)` then stores a row with `id=''` and `title=''`.

## Acceptance criteria
- [ ] An event with an empty `ID` or a blank title is logged, committed and not saved, like a malformed message.
- [ ] A valid event is still saved.
- [ ] Unit tests in `cmd/consumer/loop_test.go` with the fake store cover `{}`, `null`, empty id, blank title.

## How we'll know it worked
No row with an empty id or title can appear in Postgres from the consumer.

## Out of scope
Producer-side validation; a dead-letter topic.

## Issue
Closes #55
