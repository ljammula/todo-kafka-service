---
type: design-discussion
repos:
  - identifier: todo-service
    sha: 031cb8aa692e622900c61f309612658ee43736f5
---

# Design Discussion: cap request body and title length

## Summary of the Request

Reject write bodies over 1 MiB with 413 and titles over 500 runes with 400, before any side effect.

## Current State

A client can send a body or title of any size; it reaches memory, Kafka and Postgres. Only blank titles get a 400.

## Desired End State

POST, PUT and PATCH: body > 1 MiB (1048576 bytes) gives 413; title > 500 runes gives 400; exactly 1 MiB and exactly 500 runes pass. Everything else is unchanged.

## Scope

In: the three decode sites, two helpers, tests, one README line. Out: timeouts, rate limits, existing status codes, the consumer, migrations, new config.

## Proposed End State Architecture

Spec decisions (go-service guide): delivery, caching, upstream calls, stored data: **Not applicable**, no new I/O and no change to event or stored shape. New infrastructure: two constants, two functions, no endpoint or config variable.

```diff
 POST/PUT/PATCH
-  json.NewDecoder(r.Body).Decode(&body) != nil || titleIsWhitespaceOnly(...)  -> 400
+  decodeBody(w, r, &body)   -> 0 | 400 | 413   (reads at most 1 MiB + 1 byte)
+  titleInvalid(title)       -> blank or > 500 runes -> 400
```

```go
const (
    maxBodyBytes  = 1 << 20
    maxTitleRunes = 500
)
// decodeBody returns 0 on success, 413 if the body exceeds maxBodyBytes, else 400.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) int
// titleInvalid: titleIsWhitespaceOnly(t) || utf8.RuneCountInString(t) > maxTitleRunes
func titleInvalid(title string) bool
```

`decodeBody` does `io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))`, maps `*http.MaxBytesError` to 413, then runs the same `json.NewDecoder(bytes.NewReader(b)).Decode(dst)` as today (400 on error). Reading all first means oversize padding after a valid value is still 413, and trailing-data tolerance is unchanged. Memory is bounded at 1 MiB per request.

Complexity: at each site `if decode != nil || blank` (2 points) becomes `if status := decodeBody(...); status != 0` plus `if titleInvalid(...)` (2 points). PATCH swaps one call for another. Net change in `handleTodos`: 0, so the 36 entry stays.

**Reused:** `titleIsWhitespaceOnly` (called by `titleInvalid`), the existing decode targets, the bare-status 4xx style, `recordingPublisher`/`handler()` test helpers, the constant-beside-use pattern of `maxIdempotencyKeyLen`. Nothing is removed; the three call sites shrink to the helper calls.

## Design Questions

### 1. Bare status or a message body for the new 4xx?
- A: bare status, like every 4xx today (recommended). Least code, matches tests that assert empty bodies.
- B: short plain-text message via `http.Error` for 413 and long-title only. Matches the standards line "a 4xx says what the client got wrong", but mixes styles in one handler and adds branches to `handleTodos`.
Recommendation: A; revisit when the whole API gets error bodies.

### 2. How to measure the 1 MiB limit?
- A: `ReadAll` through `MaxBytesReader`, then decode (recommended). Strict for any oversize body.
- B: wrap the decoder in `MaxBytesReader` only. Simpler, but a valid small object plus trailing whitespace over 1 MiB would pass, missing the criterion.
Recommendation: A.

### 3. Does PATCH check a missing title?
No: only a present title is checked, as now.

## Resolved Design Questions

None settled by a person; the above go ahead on the recommendations.

## Patterns to Follow

- Named constant beside the rule: `idempotency.go:44`.
- Validation before side effects: `main.go:260-262`.
- Tests: table of named cases with `t.Run`, `handler()`, `resetStore()`, save and restore `publisher` (`main_test.go:403`).
