#!/usr/bin/env bash
# 웹 UI(web/)를 빌드한 뒤 그 결과를 포함한 서버 바이너리를 만든다.
# 결과: bin/kube-dynamic-dns
set -euo pipefail

cd "$(dirname "$0")/.."

(cd web && npm ci && npm run build)
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o bin/kube-dynamic-dns ./cmd/server
echo "built bin/kube-dynamic-dns"
