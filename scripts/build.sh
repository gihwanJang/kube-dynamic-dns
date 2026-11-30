#!/usr/bin/env bash
# Builds the web UI (web/) and then the server binary that embeds it.
# Output: bin/kube-dynamic-dns
#
# Environment:
#   VERSION  version embedded in the binary (default: `git describe`, or "dev")
#   GOOS, GOARCH  target platform (default: the current one)
#   OUTPUT   output path (default: bin/kube-dynamic-dns)
#   SKIP_WEB=1  reuse the existing web/dist instead of building the web UI
set -euo pipefail

cd "$(dirname "$0")/.."

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
OUTPUT="${OUTPUT:-bin/kube-dynamic-dns}"

if [ -z "${SKIP_WEB:-}" ]; then
  (cd web && npm ci && npm run build)
fi
mkdir -p "$(dirname "$OUTPUT")"
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X kube-dynamic-dns/internal/version.Version=${VERSION}" \
  -o "$OUTPUT" ./cmd/server
echo "built $OUTPUT ($VERSION)"
