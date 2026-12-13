---
name: before-done
description: Run before claiming a ticket is complete. Do not infer success from intent or a narrow check.
---

# Before done

1. Run `./scripts/check.sh` and read its output to the end. It must print `ALL CHECKS PASSED`.
   If it fails, fix the cause and run it again. Do not stop on a failure you could fix.
2. Re-read the ticket. For every acceptance criterion, name the test that proves it and confirm it ran.
3. Self-review the diff (`git diff`) as a senior engineer would, against
   `docs/engineering-standards.md` and the repository's design guide if it has one:
   - Is every new function small and single-purpose? Is business logic out of the handlers?
   - Does new I/O go through a small interface, with dependencies passed in and no new global state?
   - Is every returned error wrapped with context? Is anything duplicated that should be shared?
   - Are the new tests table-driven, covering success, each error path and the boundaries?
   - Security: is every input validated before use, every query parameterised, every new endpoint
     authorised like its neighbours, and no secret or personal data written to logs or code?
   - Is it the simplest change that meets the ticket, touching nothing it does not need?
   - Would a teammate understand each name and change without asking you?
   Fix what fails before you continue; do not list it as a known issue.
4. Check neighbours of what you changed: other callers of the same function or interface, the API
   spec or README for API changes, configuration or allowlists the change needs.
5. `git status` and `git diff --stat`: only files the ticket needs changed; nothing under
   `.github/`, `scripts/`, `backlog/`, `.golangci.yml`; no tests deleted or skipped.
6. Write the summary file: what changed and why, criterion to test mapping, the design choices you
   made and why, the final gate result, and anything open or uncertain.
