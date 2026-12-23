#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"

APP=Gauge.app
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS"
cp Info.plist "$APP/Contents/Info.plist"
mkdir -p "$APP/Contents/Resources"
cp windows/internal/usage/pricing.json "$APP/Contents/Resources/"
swiftc -O main.swift Pricing.swift -o "$APP/Contents/MacOS/Gauge"
codesign --force --sign - "$APP"
echo "构建完成:$(pwd)/$APP"
echo "运行:open $APP"
