---
type: research-questions
repos:
  - identifier: todo-service
    sha: d4ab8f577aed464a40235a1a1ffa9e7e2dbf48a4
flow: design-discussion
---

# Research Questions: Consumer message loop

## Key Context Pointers

- `cmd/consumer/main.go`, `pgstore/pgstore.go`, `cache/cache.go`, `event/event.go`
- `github.com/segmentio/kafka-go` v0.4.47 (`Reader.FetchMessage`, `Reader.CommitMessages`)
- `complexity_test.go`, `.golangci.yml`, `docs/design-guide/go-service.md`

## Questions

1. In `cmd/consumer/main.go`, what does the loop do for each outcome (fetch error, malformed
   message, save error, cache error, commit error)? Which statements are logged, fatal, or skipped?
2. What does `Reader.CommitMessages` do with offsets in group mode, and what happens to an
   uncommitted message while the process keeps running?
3. What does `pgstore.Store.AddWithID` guarantee (idempotency, context, timeout), and what error does
   it return?
4. Which tests, fakes and build tags exist for the consumer, the stores and Kafka? Does any test
   cover `cmd/consumer`?
5. Which repository limits apply to new code (complexity test, linters, coverage floor, design guide
   sections on Kafka, errors, timeouts, dependencies, tests)?
6. Which docs describe the consumer's failure behaviour?
