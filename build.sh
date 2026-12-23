#!/usr/bin/env bash
# Builds Callback Command Center for Windows and Linux. Pure Go, no cgo, so
# these cross-compile from anywhere. The Mac app is built on a Mac by
# build-mac.sh.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${1:-dev}"
LDFLAGS="-s -w -X main.version=${VERSION}"
export CGO_ENABLED=0 GOFLAGS=-mod=vendor
rm -rf dist && mkdir -p dist
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS -H windowsgui" -o dist/CallbackCommandCenter-windows-x64.exe .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o dist/CallbackCommandCenter-linux-x64 .
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$LDFLAGS" -o dist/CallbackCommandCenter-linux-arm64 .
ls -la dist
