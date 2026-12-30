#!/usr/bin/env bash
# check-landlock.sh checks Landlock on this machine's kernel (E01-REQ-27, threat
# E2, Landlock ADR). It is a shell script because Landlock binds a process for
# good, so the check needs processes of its own (INV-02).
#   1. The release binary starts, and logs one line about Landlock: INFO
#      "landlock enforced", or one WARN "landlock unavailable" on a kernel
#      without it. Either way it lists a folder and writes its audit file.
#   2. If the kernel has Landlock, TestLandlockEnforced (internal/fsroot)
#      restricts itself and makes system calls directly: the kernel must refuse
#      each one outside the rule set.
#
# Usage: deploy/ci/check-landlock.sh [--require] <binary from build-release.sh>
# --require fails if the kernel has no Landlock; CI uses it, so that the
# enforced case always runs somewhere.
# Prints ok or FAIL per check, and exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
require=0
if [[ ${1-} == --require ]]; then require=1; shift; fi
[[ $# -eq 1 ]] || { echo "usage: check-landlock.sh [--require] <binary>" >&2; exit 2; }
bin=$(realpath -- "$1")

fails=0
ok() { printf 'ok   %s\n' "$*"; }
# In GitHub Actions a failure is also an annotation, which can be read without
# access to the job's log.
fail() {
	local msg=$*
	printf 'FAIL %s\n' "$msg"
	fails=$((fails + 1))
	if [[ ${GITHUB_ACTIONS-} == true ]]; then
		msg=${msg//%/%25} msg=${msg//$'\r'/%0D} msg=${msg//$'\n'/%0A}
		printf '::error::%s\n' "$msg"
	fi
}

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-landlock.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
pid=
stop_shelf() {
	[[ -n $pid ]] || return
	kill "$pid" 2>/dev/null
	wait "$pid" 2>/dev/null
	pid=
}
trap 'stop_shelf; rm -rf "$work"' EXIT

# start_shelf: on free ports, with the sample config from docs/config.md. Sets
# app to the app listener's port.
start_shelf() {
	local i j
	for ((i = 0; i < 5; i++)); do
		app=$((20000 + RANDOM % 10000))
		{
			printf 'app_listen_port = %d\nfiles_listen_port = %d\n' "$app" $((app + 1))
			awk '/^```toml$/ { on = 1; next } /^```$/ && on { exit } on' "$repo/docs/config.md" |
				sed "s|/data/media|$work/media|"
		} >"$work/config/shelf.toml"
		chmod 0644 "$work/config/shelf.toml"
		"$bin" -config "$work/config/shelf.toml" >"$work/log" 2>&1 &
		pid=$!
		for ((j = 0; j < 100; j++)); do
			grep -q '"msg":"shelf ready"' "$work/log" && return 0
			kill -0 "$pid" 2>/dev/null || break
			sleep 0.1
		done
		stop_shelf
		grep -q '"msg":"cannot listen"' "$work/log" || break # else other ports
	done
	fail "Shelf does not start: $(cat "$work/log")"
	return 1
}

# release_binary sets enforced to 1 if the kernel has Landlock.
release_binary() {
	local lines page
	mkdir -p "$work/media/subfolder" "$work/config/state"
	echo hello >"$work/media/hello.txt"
	start_shelf || return

	lines=$(grep '"msg":"landlock' "$work/log")
	if [[ $lines == *$'\n'* ]]; then
		fail "more than one line about Landlock: $lines"
	elif [[ $lines =~ '"level":"INFO","msg":"landlock enforced","abi":'[1-9][0-9]*',"rules":3}'$ ]]; then
		ok "Landlock is enforced, with a rule for the folder, the config file and the state directory: $lines"
		enforced=1
	elif [[ $lines == *'"level":"WARN","msg":"landlock unavailable","reason":'* ]]; then
		if [[ $require -eq 1 ]]; then
			fail "this kernel has no Landlock, and --require needs it: $lines"
		else
			ok "the kernel has no Landlock, and Shelf says so once: $lines"
		fi
	else
		fail "no line about Landlock that the ADR knows: $(cat "$work/log")"
	fi

	page=$(curl -sS --noproxy '*' --max-time 10 -w '\nstatus %{http_code}\n' -H 'Tailscale-User-Login: alice@example.com' "http://127.0.0.2:$app/browse/media" 2>&1)
	if [[ $page == *$'\nstatus 200' && $page == *'<td><a href="/view/media/hello.txt">hello.txt</a></td><td>file</td><td>6 B</td>'* && $page == *'href="/browse/media/subfolder"'* ]]; then
		ok "Shelf lists the folder"
	else
		fail "Shelf does not list the folder: $page"
	fi
	if grep -q '"action":"sign-in".*"result":"ok"' "$work/config/state/audit/audit.jsonl"; then
		ok "Shelf writes its audit file"
	else
		fail "no sign-in in the audit file: $(cat "$work/log")"
	fi
	if grep -q '"level":"ERROR"' "$work/log"; then
		fail "Shelf logs an error: $(cat "$work/log")"
	else
		ok "Shelf logs no error"
	fi
	stop_shelf
}

direct_syscalls() {
	local out code
	mkdir "$work/test"
	out=$(cd "$repo" && SHELF_LANDLOCK_DIR=$work/test CGO_ENABLED=0 \
		go test -count=1 -timeout 60s -v -run '^TestLandlockEnforced$' ./internal/fsroot 2>&1)
	code=$?
	# A skipped test, or none at all, also exits 0.
	if [[ $code -eq 0 && $out == *'--- PASS: TestLandlockEnforced'* ]]; then
		ok "the kernel refuses direct system calls outside the rule set, on every thread"
	else
		fail "TestLandlockEnforced: $out"
	fi
}

enforced=0
release_binary
[[ $enforced -eq 0 ]] || direct_syscalls

if [[ $fails -ne 0 ]]; then
	printf '%d check(s) FAILED\n' "$fails"
	exit 1
fi
if [[ $enforced -eq 1 ]]; then
	echo "all Landlock checks ok, enforced"
else
	echo "all Landlock checks ok, but without Landlock: the enforced case did not run"
fi
