#!/usr/bin/env bash
# 전체 테스트(test/...)를 실행하고 cmd/·internal/·web/ 커버리지를 집계한다.
#
# - 단위·통합 테스트와 e2e 테스트가 실행한 서버 바이너리의 커버리지를
#   하나의 디렉터리(GOCOVERDIR 형식)에 모은 뒤 합산한다.
# - 결과: coverage/coverage.out (go tool cover 형식), coverage/coverage.html
# - MIN_COVERAGE(기본 100)보다 낮으면 실패한다.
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
