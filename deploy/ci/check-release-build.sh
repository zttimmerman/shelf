#!/usr/bin/env bash
# check-release-build.sh checks that a binary was built with the release
# settings from deploy/ci/build-release.sh (E01-REQ-47):
#   CGO_ENABLED=0, -trimpath=true and no -tags, from `go version -m`;
#   -ldflags="-s -w", from the binary itself (see below).
#
# Why -s -w is not read from `go version -m`: Go leaves -ldflags out of the
# build info whenever -trimpath is set (go.dev/issue/52372), so a release
# build never shows it there. Instead the script checks the effect: -s leaves
# no symbol table (`go tool nm` says "no symbol section"), and -w leaves no
# DWARF (no .debug_* or .zdebug_* ELF section, from readelf).
#
# It is deliberately small. Story 11's check-release-exclusion.sh (X-2) also
# reads these build-info fields, with its stand-in checks.
#
# Usage:
#   deploy/ci/check-release-build.sh <binary>
#   deploy/ci/check-release-build.sh --self-test
# Prints ok or FAIL per check; runs every check, then exits non-zero on any
# FAIL. --self-test builds the release binary and four wrong ones, and fails
# unless the check passes the first and fails each wrong one, naming the
# setting.
set -uo pipefail

check() {
	local bin=$1 fails=0 info syms sections
	ok()   { printf 'ok   %s\n' "$*"; }
	fail() { printf 'FAIL %s\n' "$*"; fails=$((fails + 1)); }

	if ! info=$(go version -m "$bin" 2>&1); then
		printf 'FAIL go version -m %s: %s\n' "$bin" "$info"
		return 1
	fi
	# Build settings lines look like "<tab>build<tab>KEY=VALUE".
	setting() { awk -F'\t' -v k="$1" '$2 == "build" && index($3, k "=") == 1 { print substr($3, length(k) + 2) }' <<<"$info"; }

	if [[ $(setting CGO_ENABLED) == 0 ]]; then ok "CGO_ENABLED=0"; else fail "CGO_ENABLED is '$(setting CGO_ENABLED)', want 0"; fi
	if [[ $(setting -trimpath) == true ]]; then ok "-trimpath=true"; else fail "-trimpath is '$(setting -trimpath)', want true"; fi
	if awk -F'\t' '$2 == "build" && index($3, "-tags=") == 1 { found = 1 } END { exit !found }' <<<"$info"; then
		fail "-tags=$(setting -tags) is set; the release build uses no build tags"
	else
		ok "no -tags"
	fi

	syms=$(go tool nm "$bin" 2>&1)
	if [[ $syms == *"no symbol section"* ]]; then
		ok '-ldflags -s: no symbol table'
	else
		fail '-ldflags -s missing: the binary has a symbol table'
	fi
	if ! command -v readelf >/dev/null; then
		fail '-ldflags -w: readelf not found, cannot check for DWARF'
	elif ! sections=$(readelf -S -W "$bin" 2>&1); then
		fail "-ldflags -w: readelf: $sections"
	elif grep -qE '\.z?debug_' <<<"$sections"; then
		fail '-ldflags -w missing: the binary has DWARF sections'
	else
		ok '-ldflags -w: no DWARF sections'
	fi

	if [[ $fails -ne 0 ]]; then
		printf '%d check(s) FAILED for %s\n' "$fails" "$bin"
		return 1
	fi
	return 0
}

self_test() {
	local repo work fails=0 out
	repo=$(cd "$(dirname "$0")/../.." && pwd)
	work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-release-check.XXXXXX") || { echo "FAIL mktemp"; return 1; }
	trap 'rm -rf "$work"' RETURN

	# The real release command must pass.
	if ! "$repo/deploy/ci/build-release.sh" "$work/release" >/dev/null; then
		echo "FAIL self-test: release build failed"
		return 1
	fi
	if out=$(check "$work/release"); then
		echo "ok   self-test: release build passes"
	else
		printf 'FAIL self-test: release build does not pass:\n%s\n' "$out"
		fails=$((fails + 1))
	fi

	# name | expected text in the FAIL line | env and flags of the wrong build
	local cases=(
		"no-trimpath|-trimpath is|CGO_ENABLED=0|-ldflags=-s -w"
		"no-strip|-ldflags -s missing|CGO_ENABLED=0|-trimpath"
		"tags|-tags=|CGO_ENABLED=0|-trimpath -ldflags=-s -w -tags=devstandin"
		"cgo|CGO_ENABLED is '1'|CGO_ENABLED=1|-trimpath -ldflags=-s -w"
	)
	local c name want cgo flags
	for c in "${cases[@]}"; do
		IFS='|' read -r name want cgo flags <<<"$c"
		local args=()
		case $flags in
		*-ldflags=-s\ -w*) args+=("-ldflags=-s -w") ;;
		esac
		[[ $flags == *-trimpath* ]] && args+=(-trimpath)
		[[ $flags == *-tags=devstandin* ]] && args+=(-tags=devstandin)
		if ! (cd "$repo" && env "$cgo" GOWORK=off GOOS=linux GOARCH=amd64 GOFLAGS= go build "${args[@]}" -o "$work/$name" ./cmd/shelf); then
			echo "FAIL self-test $name: build failed"
			fails=$((fails + 1))
			continue
		fi
		if out=$(check "$work/$name"); then
			echo "FAIL self-test $name: the check passed a wrong build"
			fails=$((fails + 1))
		elif grep -qF -- "$want" <<<"$(grep '^FAIL' <<<"$out")"; then
			echo "ok   self-test $name: check fails naming '$want'"
		else
			printf 'FAIL self-test %s: check failed without naming %s:\n%s\n' "$name" "$want" "$out"
			fails=$((fails + 1))
		fi
	done
	[[ $fails -eq 0 ]]
}

case ${1:-} in
'') echo "usage: check-release-build.sh <binary> | --self-test" >&2; exit 2 ;;
--self-test) self_test ;;
*) check "$1" ;;
esac
