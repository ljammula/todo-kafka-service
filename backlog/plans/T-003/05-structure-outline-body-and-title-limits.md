---
type: structure-outline
repos:
  - identifier: todo-service
    sha: 031cb8aa692e622900c61f309612658ee43736f5
---

# Outline: cap request body and title length

Add `decodeBody` and `titleInvalid` to `main.go`, call them from the three existing sites, test, document. Two phases so each ends green.

## Desired End State

Oversize bodies get 413 and long titles 400 on POST, PUT and PATCH with no publish or store change; all else as before.

## Implementation Overview

- [ ] Phase 1: Body cap (413) on POST, PUT, PATCH
- [ ] Phase 2: Title cap (400) and README note

## Phase 1: Body cap (413)

First, because it is independent of the title rule and the larger risk.

### Change Outline

```text
main.go
  + maxBodyBytes, decodeBody(w, r, dst) int
  ~ POST/PUT/PATCH: replace json.NewDecoder(r.Body).Decode with decodeBody; 413 on status
main_test.go
  + TestOversizeBodyRejected (table: POST, PUT, PATCH; 1 MiB+1 padded valid JSON -> 413, no publish, store unchanged)
  + case: exactly 1 MiB padded valid JSON -> accepted (201 / 200)
```

Tests use `handler()`, `recordingPublisher` and a seeded todo for PUT and PATCH. POST also runs once through `withIdempotencyFakes` with a key to show no claim is left.

### Validation

#### Automated Verification

- [ ] `go test -race -run 'Oversize|Whitespace|Update|Patch' ./...` new and old cases pass.
- [ ] `go test -run TestFunctionComplexity .` `handleTodos` still 36 or lower.

#### Manual Verification

None needed.

## Phase 2: Title cap (400) and docs

### Change Outline

```text
main.go
  + maxTitleRunes, titleInvalid(title) bool   (wraps titleIsWhitespaceOnly)
  ~ three sites call titleInvalid instead of titleIsWhitespaceOnly
main_test.go
  + TestTitleLength (table, POST/PUT/PATCH): 500 ASCII ok; 501 -> 400; 500 x "é" (1000 bytes) ok; 501 x "é" -> 400; no publish/store change on 400
README.md
  ~ Endpoints table: POST row and PUT/PATCH row state 1 MiB body and 500-rune title limits
```

No integration test: no real store or broker behaviour changes. No `-race` need beyond the gate; no goroutines added.

### Validation

#### Automated Verification

- [ ] `make test` and `go vet ./...`.
- [ ] `./scripts/check.sh` passes (lint, coverage >= 40%, govulncheck, `make verify`).

#### Manual Verification

Read the README rows once for accuracy. The ticket has no "How we'll know it worked" section.

## Open Questions

Design questions 1 (bare status vs message body) and 2 (ReadAll vs wrapped decoder) in `04-design-discussion-body-and-title-limits.md`; both proceed on the recommended option A.
