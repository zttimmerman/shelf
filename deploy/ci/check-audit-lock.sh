#!/usr/bin/env bash
# check-audit-lock.sh checks the audit lock between processes (E01-REQ-53,
# audit rotation ADR). It is a shell script because a Go test cannot start a
# second process (INV-02).
#   1. Two release-built Shelf processes share a state directory. The second
#      logs one ERROR line, for the step lock, starts, and leaves the audit
#      folder unchanged. Once both have stopped, a third gets the lock.
#   2. flock(1) holds the lock while TestLockHeldByAnotherProcess
#      (internal/state) writes entries, lets go when the test says so, and the
#      next entry reaches the file.
#
# Usage: deploy/ci/check-audit-lock.sh <binary from build-release.sh>
# Prints ok or FAIL per check, and exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
[[ $# -eq 1 ]] || { echo "usage: check-audit-lock.sh <binary>" >&2; exit 2; }
bin=$(realpath -- "$1")

fails=0
ok()   { printf 'ok   %s\n' "$*"; }
fail() { printf 'FAIL %s\n' "$*"; fails=$((fails + 1)); }

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-audit-lock.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
declare -A pids=()
cleanup() {
	if [[ ${#pids[@]} -gt 0 ]]; then
		kill "${pids[@]}" 2>/dev/null
		wait "${pids[@]}" 2>/dev/null
	fi
	rm -rf "$work"
}
trap cleanup EXIT

# start_shelf NAME: on free ports, with the sample config from docs/config.md
# as config/NAME.toml, so every Shelf here has the state directory
# config/state. The log is NAME.log.
start_shelf() {
	local name=$1 app i j
	for ((i = 0; i < 5; i++)); do
		app=$((20000 + RANDOM % 10000))
		{
			printf 'app_listen_port = %d\nfiles_listen_port = %d\n' "$app" $((app + 1))
			awk '/^```toml$/ { on = 1; next } /^```$/ && on { exit } on' "$repo/docs/config.md" |
				sed "s|/data/media|$work/media|"
		} >"$work/config/$name.toml"
		chmod 0644 "$work/config/$name.toml"
		"$bin" -config "$work/config/$name.toml" >"$work/$name.log" 2>&1 &
		pids[$name]=$!
		for ((j = 0; j < 100; j++)); do
			grep -q '"msg":"shelf ready"' "$work/$name.log" && return 0
			kill -0 "${pids[$name]}" 2>/dev/null || break
			sleep 0.1
		done
		stop_shelf "$name"
		grep -q '"msg":"cannot listen"' "$work/$name.log" || break # else other ports
	done
	fail "the $name Shelf does not start: $(cat "$work/$name.log")"
	return 1
}

stop_shelf() {
	kill "${pids[$1]}" 2>/dev/null
	wait "${pids[$1]}" 2>/dev/null
	unset "pids[$1]"
}

# want_errors NAME STEP: the log's only ERROR line is for STEP; an empty STEP
# means no ERROR line.
want_errors() {
	local errors n=0
	errors=$(grep '"level":"ERROR"' "$work/$1.log")
	[[ -z $errors ]] || n=$(wc -l <<<"$errors")
	if [[ -z $2 && $n -eq 0 ]]; then
		ok "the $1 Shelf starts and logs no error"
	elif [[ -n $2 && $n -eq 1 && $errors == *"\"step\":\"$2\""* ]]; then
		ok "the $1 Shelf starts and logs one error, for the step $2"
	else
		fail "the $1 Shelf logs $n errors, want ${2:+one for the step }${2:-none}: $errors"
	fi
}

# snapshot: names, types, modes, inodes, sizes, times and contents.
snapshot() {
	(cd "$work/config/state/audit" &&
		find . -printf '%p %y %m %i %s %T@ %C@\n' | LC_ALL=C sort &&
		find . -type f -exec sha256sum {} + | LC_ALL=C sort)
}

two_shelves() {
	local before after
	mkdir -p "$work/media" "$work/config/state"

	start_shelf first || return
	want_errors first ''
	if ! before=$(snapshot) || [[ $before != *'./audit.jsonl f 600 '* || $before != *'./lock f 600 '* ]]; then
		fail "the first Shelf's audit folder lacks a live file or a lock of mode 0600: $before"
		return
	fi

	start_shelf second || return
	want_errors second lock
	stop_shelf second
	after=$(snapshot)
	if [[ $after == "$before" ]]; then
		ok "the second Shelf leaves the audit folder unchanged"
	else
		fail "the second Shelf changed the audit folder:"$'\n'"$(diff <(echo "$before") <(echo "$after"))"
	fi
	stop_shelf first

	start_shelf third || return
	want_errors third ''
	stop_shelf third
}

held_by_flock() {
	local dir=$work/held out i
	mkdir -p "$dir/state/audit"
	mkfifo "$dir/release" "$dir/released"
	(
		exec 9>"$dir/state/audit/lock"
		flock --exclusive --nonblock 9 || exit 1
		: >"$dir/locked"
		read -r _ <"$dir/release"
		exec 9>&-
		echo >"$dir/released"
	) &
	pids[flock]=$!
	for ((i = 0; i < 100; i++)); do
		[[ -e $dir/locked ]] && break
		sleep 0.1
	done
	if [[ ! -e $dir/locked ]]; then
		fail "flock(1) cannot take the lock"
		return
	fi

	out=$(cd "$repo" && SHELF_AUDIT_LOCK_DIR=$dir \
		go test -count=1 -timeout 60s -v -run '^TestLockHeldByAnotherProcess$' ./internal/state 2>&1)
	# A skipped test, or none at all, also exits 0.
	if [[ $? -eq 0 && $out == *'--- PASS: TestLockHeldByAnotherProcess'* ]]; then
		ok "a lock that flock(1) holds keeps entries out of the file until it is released"
	else
		fail "TestLockHeldByAnotherProcess: $out"
	fi
}

two_shelves
held_by_flock

if [[ $fails -ne 0 ]]; then
	printf '%d check(s) FAILED\n' "$fails"
	exit 1
fi
echo "all audit lock checks ok"
