---
type: research-questions
repos:
  - identifier: todo-service
    sha: 031cb8aa692e622900c61f309612658ee43736f5
flow: design-discussion
---

# Research Questions: request body and title handling

## Key Context Pointers

`main.go` (`handleTodos`, `titleIsWhitespaceOnly`), `main_test.go`, `idempotency_test.go`, `complexity_test.go`, `README.md` Endpoints table.

## Questions

1. How do POST, PUT and PATCH in `handleTodos` read and decode the body, and in what order do they validate before any side effect (idempotency claim, publish, store)?
2. Where is the title validated today, and who else calls `titleIsWhitespaceOnly`?
3. What does `encoding/json.Decoder.Decode` do with bytes after the first JSON value, and what does `http.MaxBytesReader` report when the limit is hit?
4. What complexity budget does `handleTodos` have, and how does `complexity_test.go` enforce it?
5. What test helpers and publisher stubs exist, and what do existing 4xx tests assert about the response body?
6. Which docs describe request validation and need to move with the code?
