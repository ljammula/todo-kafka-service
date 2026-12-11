# QA report: issue #33

- Reviewed commit: `8e4a85ac481910e81651e720b55e824e69570251`
- Acceptance criteria: 5/5 passed
- Local verification: `go build ./... && go vet ./... && go test ./...`
- Result: build, vet, and all Go test packages passed. Full output is in `verify.log`.
- Project verifier: the repository contains only the unconfigured `verify-app` starter with an empty feature map, so there is no mapped feature scenario to run.
- UI/UX review: n/a; this change is an HTTP API and does not alter screens or controls.
- Screenshots: intentionally not captured; the acceptance criteria are API behaviors verified by Go HTTP handler tests.
- Limits: no separate live server or external dependency run was configured for this card. CI check data was empty at the supplied PR head.

## Acceptance criteria evidence

| AC | Result | Evidence |
|---|---|---|
| POST returns a supplied due date and omits an absent date | Passed | `TestTodoDueDates` → `post includes due date and omits absent date` |
| POST, PUT, PATCH reject invalid dates without changing state | Passed | `TestTodoDueDates` → `invalid dates do not mutate todos` |
| PATCH null clears; omission preserves | Passed | `TestTodoDueDates` → `put replaces and patch preserves or clears date` |
| Overdue means unfinished and before UTC today, with injectable clock | Passed | `TestOverdueFilterUsesUTCClockAndCombinesWithDone` |
| Overdue combines with done; invalid values return 400 | Passed | `TestOverdueFilterUsesUTCClockAndCombinesWithDone` |

## Test-gap check

Each AC has a direct HTTP handler test in `main_test.go`. Edge cases covered include an impossible calendar day, malformed date formatting, invalid query values, repeated query values, today/future/undated/done todos, PATCH preservation and clearing. No high-priority test gap requiring a code change was found.
