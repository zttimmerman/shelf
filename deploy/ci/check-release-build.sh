#!/usr/bin/env bash
# check-release-build.sh checks that a binary was built with the release
# settings from deploy/ci/build-release.sh (E01-REQ-47):
#   - the exact build settings in `go version -m`: -buildmode=exe,
#     -compiler=gc, -trimpath=true, CGO_ENABLED=0, GOOS=linux, GOARCH=amd64,
#     GOAMD64=v1, and vcs.modified=false when vcs info is present. Any other
#     setting fails: -tags, -gcflags, -asmflags, -ldflags, GOEXPERIMENT,
#     GOFIPS140, -race, DefaultGODEBUG and the rest.
#   - -ldflags="-s -w", from the binary itself (see below).
#   - reproducibility: build-release.sh, run again from this checkout into a
#     temp path, gives the same SHA-256. This catches what build info cannot
#     show, such as -X or other -ldflags, and a different Go toolchain.
#
# Why -s -w is not read from `go version -m`: Go leaves -ldflags out of the
# build info whenever -trimpath is set (go.dev/issue/52372), so a release
# build never shows it there. Instead the script checks the effect: -s leaves
# no symbol table (`go tool nm` says "no symbol section"), and -w leaves no
# DWARF (no .debug_* or .zdebug_* ELF section, from readelf).
#
# vcs.modified=false needs a clean checkout: build from a committed tree.
# When the build has no vcs info at all (no .git, or -buildvcs=false) that
# check is skipped with an ok line saying so; CI's checkout has vcs info.
#
# --settings runs every check but the last, reproducibility. It is for X-2 in
# check-release-exclusion.sh, which also checks binaries built with no .git
# (the development image); a rebuild here has vcs info, so its bytes differ.
#
# Usage:
#   deploy/ci/check-release-build.sh <binary>
#   deploy/ci/check-release-build.sh --settings <binary>
#   deploy/ci/check-release-build.sh --self-test
# Prints ok or FAIL per check; runs every check, then exits non-zero on any
# FAIL. --self-test builds the release binary and wrong ones, and fails unless
# the check passes the first and fails each wrong one, naming the setting.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)

# check BINARY [settings]: with "settings", no reproducibility check.
check() {
	local bin=$1 mode=${2:-full} fails=0 info syms sections key val want work='' sum_bin sum_ref out
	ok()   { printf 'ok   %s\n' "$*"; }
	fail() { printf 'FAIL %s\n' "$*"; fails=$((fails + 1)); }

	if ! info=$(go version -m "$bin" 2>&1); then
		printf 'FAIL go version -m %s: %s\n' "$bin" "$info"
		return 1
	fi
	# Build settings lines look like "<tab>build<tab>KEY=VALUE".
	local -A settings=()
	local kv
	while IFS= read -r kv; do
		[[ -n $kv ]] || continue
		key=${kv%%=*}
		val=${kv#*=}
		settings[$key]=$val
	done < <(awk -F'\t' '$2 == "build" { print $3 }' <<<"$info")

	# The exact settings a release build has, as KEY=VALUE.
	local -a required=(-buildmode=exe -compiler=gc -trimpath=true CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1)
	local -A expected=()
	for want in "${required[@]}"; do
		key=${want%%=*}
		val=${want#*=}
		expected[$key]=1
		if [[ ${settings[$key]-} == "$val" ]]; then
			ok "$want"
		elif [[ -v settings[$key] ]]; then
			fail "$key is '${settings[$key]}', want $val"
		else
			fail "$key is not set, want $val"
		fi
	done

	# vcs info: allowed, and then the tree must have been clean.
	if [[ -v settings[vcs] ]]; then
		expected[vcs]=1 expected[vcs.revision]=1 expected[vcs.time]=1 expected[vcs.modified]=1
		if [[ ${settings[vcs.modified]-} == false ]]; then
			ok "vcs.modified=false (built from commit ${settings[vcs.revision]-?})"
		else
			fail "vcs.modified is '${settings[vcs.modified]-}', want false: build from a clean, committed tree"
		fi
	else
		ok "no vcs info in the build (not built in a checkout); vcs.modified not checked"
	fi

	# Anything else is a setting the release build never has.
	for key in "${!settings[@]}"; do
		[[ -v expected[$key] ]] && continue
		case $key in
		-tags) fail "-tags=${settings[$key]} is set; the release build uses no build tags" ;;
		*) fail "$key=${settings[$key]} is set; the release build has no $key" ;;
		esac
	done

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

	# Reproducibility: the release command, run again, gives the same bytes.
	if [[ $mode == settings ]]; then
		:
	elif ! work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-release-rebuild.XXXXXX"); then
		fail "reproducibility: mktemp failed"
	elif ! out=$(env GOOS=linux GOARCH=amd64 "$repo/deploy/ci/build-release.sh" "$work/shelf" 2>&1); then
		fail "reproducibility: build-release.sh failed: $out"
	else
		sum_bin=$(sha256sum "$bin" | cut -d' ' -f1)
		sum_ref=$(sha256sum "$work/shelf" | cut -d' ' -f1)
		if [[ -n $sum_bin && $sum_bin == "$sum_ref" ]]; then
			ok "reproducible: SHA-256 $sum_bin matches a fresh build-release.sh build"
		else
			fail "reproducibility: SHA-256 $sum_bin differs from a fresh release build ($sum_ref)"
		fi
	fi
	[[ -n ${work-} ]] && rm -rf "$work"

	if [[ $fails -ne 0 ]]; then
		printf '%d check(s) FAILED for %s\n' "$fails" "$bin"
		return 1
	fi
	return 0
}

self_test() {
	local work fails=0 out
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

	# name | expected text in a FAIL line | env of the wrong build | go build
	# flags, separated by ';'
	local cases=(
		"no-trimpath|-trimpath is not set|CGO_ENABLED=0|-ldflags=-s -w"
		"no-strip|-ldflags -s missing|CGO_ENABLED=0|-trimpath"
		"tags|-tags=devstandin is set|CGO_ENABLED=0|-trimpath;-ldflags=-s -w;-tags=devstandin"
		"cgo|CGO_ENABLED is '1'|CGO_ENABLED=1|-trimpath;-ldflags=-s -w"
		"arm64|GOARCH is 'arm64'|CGO_ENABLED=0 GOARCH=arm64|-trimpath;-ldflags=-s -w"
		"goamd64|GOAMD64 is 'v3'|CGO_ENABLED=0 GOAMD64=v3|-trimpath;-ldflags=-s -w"
		"gcflags|-gcflags=all=-N is set|CGO_ENABLED=0|-trimpath;-ldflags=-s -w;-gcflags=all=-N"
		"ldflags-X|differs from a fresh release build|CGO_ENABLED=0|-trimpath;-ldflags=-s -w -X main.x=y"
	)
	local c name want envs flags
	for c in "${cases[@]}"; do
		IFS='|' read -r name want envs flags <<<"$c"
		local -a args=() envv=()
		IFS=';' read -ra args <<<"$flags"
		IFS=' ' read -ra envv <<<"$envs"
		if ! (cd "$repo" && env -u GOEXPERIMENT -u GOFIPS140 -u GOAMD64 GOENV=off GOTOOLCHAIN=local GOWORK=off GOOS=linux GOARCH=amd64 GOFLAGS= "${envv[@]}" \
			go build "${args[@]}" -o "$work/$name" ./cmd/shelf); then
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
'') echo "usage: check-release-build.sh <binary> | --settings <binary> | --self-test" >&2; exit 2 ;;
--self-test) self_test ;;
--settings) check "${2:?--settings needs a binary}" settings ;;
*) check "$1" ;;
esac
