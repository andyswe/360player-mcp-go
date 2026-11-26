#!/usr/bin/env bash
# Build bin/360player-mcp (static, version from git describe when available).
set -euo pipefail
cd "$(dirname "$0")/.."
command -v go >/dev/null || { echo "build.sh: go not found; install Go 1.25+" >&2; exit 1; }
version=$(git describe --tags --always --dirty 2>/dev/null || date -u +dev-%Y%m%d%H%M)
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$version" -o bin/360player-mcp ./cmd/360player-mcp
echo "built bin/360player-mcp $(bin/360player-mcp -version)"
