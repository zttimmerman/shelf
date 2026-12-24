#!/usr/bin/env bash
# build-release.sh is Shelf's one release build command (E01-REQ-47).
# docs/release-build.md explains each setting. Do not add build tags.
#
# Usage: deploy/ci/build-release.sh [output path]   (default: bin/shelf)
# GOOS and GOARCH default to linux/amd64; set them to cross-build.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-bin/shelf}

cd "$repo"
env CGO_ENABLED=0 GOWORK=off GOOS="${GOOS:-linux}" GOARCH="${GOARCH:-amd64}" GOFLAGS= \
	go build -trimpath -ldflags="-s -w" -o "$out" ./cmd/shelf
