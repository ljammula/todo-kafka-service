---
name: tdd
description: Test-driven development for a ticket or bug fix in this repo. Use before writing production code for any acceptance criterion.
---

# TDD

For each acceptance criterion in the ticket:

1. **Red.** Write the smallest test that states the criterion. For a bug, the test reproduces the bug.
   Run only that test and confirm it fails for the expected reason (not a compile error or a typo).
2. **Green.** Write the least production code that makes it pass. Run the focused package tests.
3. **Refactor.** With the tests green, bring the code up to `docs/engineering-standards.md`:
   split long functions, move logic out of handlers, put I/O behind small interfaces, remove
   duplication, name things clearly. Run the tests again after each step.

Rules:
- Every acceptance criterion maps to at least one test you can name.
- Tests are table-driven: one test function per behaviour, named cases run with `t.Run`.
- Unit tests use fakes of interfaces, never live services; follow the existing `*_test.go` style.
- Cover the error paths the ticket mentions (bad input, not found), not only the happy path.
- Never change an existing test's expectation to make it pass unless the ticket explicitly changes that behavior; say so in the summary when it does.
