#!/usr/bin/env bash
# build-release.sh is Shelf's one release build command (E01-REQ-47).
# docs/release-build.md explains each setting. Do not add build tags.
#
# Usage: deploy/ci/build-release.sh [output path]   (default: bin/shelf)
# GOOS and GOARCH default to linux/amd64; set them to cross-build.
#
# Only GOOS and GOARCH come from the caller. Every other setting that changes
# the binary is fixed here: GOENV=off ignores the user's `go env -w` file, and
# the per-architecture, experiment and FIPS variables are unset so each takes
# its default (GOAMD64=v1).
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
out=${1:-bin/shelf}

cd "$repo"
env -u GOEXPERIMENT -u GOFIPS140 -u GODEBUG \
	-u GOAMD64 -u GOARM -u GOARM64 -u GO386 -u GOMIPS -u GOMIPS64 \
	-u GOPPC64 -u GORISCV64 -u GOWASM -u GOROOT_FINAL \
	GOENV=off GOTOOLCHAIN=local GOFLAGS= GOWORK=off CGO_ENABLED=0 \
	GOOS="${GOOS:-linux}" GOARCH="${GOARCH:-amd64}" \
	go build -trimpath -ldflags="-s -w" -o "$out" ./cmd/shelf
