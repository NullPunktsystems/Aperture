#!/usr/bin/env bash
set -euo pipefail
TS="${NULLPUNKT_BUILD_TIMESTAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
LDFLAGS="-s -w -X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp=${TS}"
OUT_DIR="${1:-dist}"
mkdir -p "$OUT_DIR"
CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o "$OUT_DIR/aperture-cli" ./cmd/aperture-cli
CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o "$OUT_DIR/aperture-mcp" ./cmd/aperture-mcp
CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o "$OUT_DIR/aperture-server" ./cmd/aperture-server
echo "Built Aperture headless binaries in $OUT_DIR (BuildTimestamp=${TS})"
