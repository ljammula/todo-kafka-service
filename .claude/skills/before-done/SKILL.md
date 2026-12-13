---
name: before-done
description: Run before claiming a ticket is complete. Do not infer success from intent or a narrow check.
---

# Before done

1. Run `./scripts/check.sh` and read its output to the end. It must print `ALL CHECKS PASSED`.
   If it fails, fix the cause and run it again. Do not stop on a failure you could fix.
2. Re-read the ticket. For every acceptance criterion, name the test that proves it and confirm it ran.
3. Check neighbours of what you changed: other handlers or callers of the same interface,
   `OpenApi-v1.yaml` for API changes, the query-param allowlist for new parameters.
4. `git status` and `git diff --stat`: only files the ticket needs changed; nothing under
   `.github/`, `scripts/`, `backlog/`, `.golangci.yml`; no tests deleted or skipped.
5. Write the summary file: what changed and why, criterion to test mapping, the final gate result,
   and anything open or uncertain. If a check could not run, say exactly which and why.
