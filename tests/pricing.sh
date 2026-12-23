#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
node scripts/sync-pricing.js --check
node tests/pricing.js
(cd windows && go test ./...)
if [[ $(uname) == Darwin ]]; then
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    cp windows/internal/usage/pricing.json "$tmp/"
    swiftc Pricing.swift tests/main.swift -o "$tmp/check"
    "$tmp/check"
fi
