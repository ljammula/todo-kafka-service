---
id: T-009
title: Pass the stores and publisher to the handlers instead of package variables
type: chore
status: in-review
plan: review
---

## Context
`main.go` keeps its dependencies in package-level variables (`store`, `durableStore`, `idempotency`, `publisher`),
set in `main()`. Tests swap them and restore them (`prev := durableStore ... defer`), about 30 times in
`main_test.go`. New tests copy that pattern, which the standards now forbid (no monkeypatching), and it makes the
handlers hard to extend. #64 started the other way: `serveDurable` takes the store as a parameter.

## Acceptance criteria
- [ ] A `server` type holds the dependencies, built once in `main()`; handlers are its methods (or close over it).
- [ ] No package-level variable holds a store, cache, publisher or idempotency store.
- [ ] Tests build a `server` with fakes; no test assigns a package-level variable.
- [ ] Behaviour and routes are unchanged; the gate passes.

## How we'll know it worked
`grep -n 'prev :=' *_test.go` finds nothing, and a new handler test needs no global setup.

## Out of scope
Changing any endpoint, status code or storage behaviour; the consumer binary.

## Issue
Closes #68
