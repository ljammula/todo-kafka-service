---
date: 2026-12-15
repos:
  - identifier: "todo-service"
    sha: 031cb8aa692e622900c61f309612658ee43736f5
topic: "Request body and title handling"
type: research
tags: [research, http, validation]
status: complete
flow: design-discussion
---

# Research: request body and title handling

## Research Question

See `02-research-questions-body-and-title-limits.md` (six questions, answered in order below).

## Research Methodology

Facts from reading `main.go`, the tests, and docs. Checks were not run; no code changed.

## Summary

Three cases of `handleTodos` decode the body straight from `r.Body` with `json.NewDecoder(r.Body).Decode` and no size limit. The only title rule is `titleIsWhitespaceOnly`. All three cases check the body before any side effect, so a rejection placed at the same spot publishes and stores nothing. `handleTodos` is already over the complexity limit (36 against 25) and may not grow.

## Detailed Findings

### 1. Each write case decodes unbounded and validates before side effects

| Case | Decode and title check | Line | First side effect |
|---|---|---|---|
| POST | `Decode(&body) != nil \|\| titleIsWhitespaceOnly` -> 400 | `main.go:260` | idempotency `Claim` (~l.275), then publish |
| PUT | same expression -> 400 | `main.go:346` | `store.patch` |
| PATCH | decode -> 400; then `empty()` -> 400; then `Title != nil && titleIsWhitespaceOnly` -> 400 | `main.go:372` | `store.patch` |

Every 4xx here writes the status only, with an empty body. The decode targets are request-local structs (`todoPatch` for PATCH), not stored types.

#### Testing Patterns

`main_test.go`: `handler(path, method, body)` calls `handleTodos` through `httptest`; `resetStore()`; `recordingPublisher` (l.89). `TestWhitespaceOnlyPostRejectedBeforePublishOrStore` and `TestWhitespaceOnlyPutAndPatchDoNotMutate` assert 400, empty body, no publish, no store change. `idempotency_test.go`: `withIdempotencyFakes` swaps `idempotency` and `publisher` for `fakeIdempotency` and `countingPublisher`, with `t.Cleanup`.

### 2. `titleIsWhitespaceOnly` is the single title rule, used at three sites

Defined `main.go:180`; callers are only the three sites above (grep over all `.go` files). The consumer (`cmd/consumer`) does not validate titles.

### 3. `Decoder.Decode` stops after the first value; `MaxBytesReader` errors with `*http.MaxBytesError`

`json.Decoder.Decode` reads one value and ignores what follows. A small valid object followed by megabytes of whitespace would decode without ever reading past the limit if only `MaxBytesReader` wraps the decoder. `http.MaxBytesReader` returns `*http.MaxBytesError` once more than `n` bytes are read (Go 1.19+; `go.mod` is 1.27). `io.ReadAll` on it reads to EOF, so the whole body is measured.

### 4. `handleTodos` is a known exception at 36 decision points

`complexity_test.go:21` lists `main.go:handleTodos: 36`; it fails if the count grows, or if the entry is stale after shrinking. Helpers are separate functions and count on their own.

### 5. No docs state a body or title limit

`README.md` Endpoints table (l.~84) describes POST and the 255-char key limit only. `spec/contract.md` has no title or body text. `ARCHITECTURE.md` was not found to mention validation.

## Code References

- `main.go:178-182` title rule; `:258-262`, `:343-348`, `:365-376` the three decode sites; `:271` header-length cap precedent (`maxIdempotencyKeyLen`, `idempotency.go:44`).
- `main_test.go:403-513` whitespace tests; `idempotency_test.go:50-78` fakes; `complexity_test.go`.
- Coverage is the key files, not exhaustive.

## Architecture Documentation

Handlers are plain functions on package-level `store`, `publisher`, `idempotency` swapped in tests. 4xx responses are bare statuses. Limits live as named constants beside their use.

## Open Questions

None about current behaviour.
