#!/usr/bin/env bash
# The one gate. The agent runs it before it finishes; the ticket workflow runs it
# before opening a PR; CI runs it on every PR. Same list everywhere.
set -euo pipefail
cd "$(dirname "$0")/.."

COVERAGE_MIN="${COVERAGE_MIN:-40}"   # unit-test coverage was 41.7% when the kit was added
LINT_BASE="${LINT_BASE:-origin/main}"  # lint reports only issues new since main: the existing code predates the linter

step() { printf '\n== %s\n' "$1"; }

step "go mod tidy (no diff)"
go mod tidy -diff

step "gofmt"
unformatted="$(gofmt -s -l . | grep -v '^vendor/' || true)"
if [ -n "$unformatted" ]; then
  echo "not gofmt -s clean:"; echo "$unformatted"; exit 1
fi

step "go vet"
go vet ./...

step "golangci-lint"
golangci-lint run --new-from-merge-base="$LINT_BASE" ./...

step "go build"
go build ./...

step "go test -race with coverage"
go test -race -covermode=atomic -coverprofile=coverage.out ./...

step "coverage >= ${COVERAGE_MIN}%"
total="$(go tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$3); print $3}')"
echo "total coverage: ${total}%"
awk -v t="$total" -v m="$COVERAGE_MIN" 'BEGIN { exit !(t >= m) }' \
  || { echo "coverage ${total}% is below ${COVERAGE_MIN}%"; exit 1; }

step "govulncheck (advisory: reports vulnerabilities, does not fail the gate)"
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0   # pinned: bump on purpose, not by surprise
gobin="$(go env GOBIN)"; vst=0
"${gobin:-$(go env GOPATH)/bin}/govulncheck" ./... || vst=$?
case "$vst" in
  0) ;;
  3) echo "govulncheck found vulnerabilities (above): advisory, the gate goes on. Fix them in their own ticket." ;;
  *) echo "govulncheck could not run (exit $vst)"; exit "$vst" ;;
esac

step "integration tests against Postgres, Kafka and Redis (the box's services, else make verify with Docker)"
if [ "${SKIP_INTEGRATION:-0}" = 1 ]; then
  echo "skipped: SKIP_INTEGRATION=1"
elif command -v getent >/dev/null && getent hosts kafka >/dev/null 2>&1; then
  # In the ticket-to-pr local runner's box: no Docker; the runner started the services from
  # .ticket-to-pr/compose.yml and they answer by name.
  make verify-integration PG_ADDR=postgres:5432 KAFKA_BROKERS=kafka:9092 REDIS_ADDR=redis:6379
else
  make verify
fi

echo; echo "ALL CHECKS PASSED"
