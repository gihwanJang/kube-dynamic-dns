#!/usr/bin/env bash
# Runs all tests (test/...) and aggregates coverage for cmd/, internal/, and web/.
#
# - Coverage from unit/integration tests and from the server binary run by the e2e tests
#   is collected into one directory (GOCOVERDIR format) and merged.
# - Output: coverage/coverage.out (go tool cover format), coverage/coverage.html
# - Fails if coverage is below MIN_COVERAGE (default 100).
set -euo pipefail

cd "$(dirname "$0")/.."
MIN_COVERAGE="${MIN_COVERAGE:-100}"
OUT=coverage
RAW="$PWD/$OUT/raw"

rm -rf "$OUT"
mkdir -p "$RAW"

go test -cover -coverpkg=./cmd/...,./internal/...,./web/... ./test/... -args -test.gocoverdir="$RAW"

go tool covdata textfmt -i="$RAW" -o "$OUT/coverage.out"
go tool cover -html="$OUT/coverage.out" -o "$OUT/coverage.html"
go tool cover -func="$OUT/coverage.out" | grep -v '100.0%' || true

total=$(go tool cover -func="$OUT/coverage.out" | awk '/^total:/ {sub("%", "", $3); print $3}')
echo "total coverage: ${total}% (min ${MIN_COVERAGE}%)"
awk -v t="$total" -v m="$MIN_COVERAGE" 'BEGIN { exit (t + 0 < m + 0) }' || {
  echo "coverage below ${MIN_COVERAGE}%" >&2
  exit 1
}
