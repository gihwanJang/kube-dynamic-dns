#!/usr/bin/env bash
# Builds the web UI (web/) and then the server binary that embeds it.
# Output: bin/kube-dynamic-dns
set -euo pipefail

cd "$(dirname "$0")/.."

(cd web && npm ci && npm run build)
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o bin/kube-dynamic-dns ./cmd/server
echo "built bin/kube-dynamic-dns"
