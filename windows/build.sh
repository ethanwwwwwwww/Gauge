#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

mkdir -p dist
echo "Building Gauge.exe (windows/amd64)..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui -s -w" -o dist/Gauge.exe ./cmd/gauge
echo "Built: $(pwd)/dist/Gauge.exe"
ls -lh dist/Gauge.exe
