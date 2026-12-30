#!/usr/bin/env bash
# check-browser.sh runs TestBrowser (cmd/shelf) in Chrome: no script in a user's
# HTML or SVG file runs, the detailed view shows a photo and plays and seeks
# video and audio, and a listing shows thumbnails and placeholders, as rows and
# as a grid (E02-REQ-23, E02-REQ-24, E02-REQ-25, E02-REQ-32 to E02-REQ-35, threat
# I2). It is a shell script because a Go test cannot start chromedriver (INV-02).
#
# Usage: deploy/ci/check-browser.sh
# It needs Chrome and a chromedriver of the same version. GitHub's runner has
# both, so neither is installed or pinned here (INV-15).
#   CHROMEWEBDRIVER          the folder chromedriver is in, as the runner sets
#                            it; if unset, chromedriver comes from PATH
#   SHELF_CHROME             the Chrome to use, if not the one that chromedriver
#                            finds by itself
#   SHELF_CHROME_NO_SANDBOX  1 to run Chrome without its own sandbox, in a
#                            container where that cannot work. Shelf's checks are
#                            the same without it
#
# Prints ok or FAIL, and exits non-zero on FAIL. It fails if there is no browser
# or the test did not run.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
[[ $# -eq 0 ]] || { echo "usage: check-browser.sh" >&2; exit 2; }

# In GitHub Actions a failure is also an annotation, which can be read without
# access to the job's log.
fail() {
	local msg=$*
	printf 'FAIL %s\n' "$msg"
	if [[ ${GITHUB_ACTIONS-} == true ]]; then
		msg=${msg//%/%25} msg=${msg//$'\r'/%0D} msg=${msg//$'\n'/%0A}
		printf '::error::%s\n' "$msg"
	fi
	exit 1
}

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-browser.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
pid=
cleanup() {
	if [[ -n $pid ]]; then
		kill "$pid" 2>/dev/null
		wait "$pid" 2>/dev/null
	fi
	rm -rf "$work"
}
trap cleanup EXIT

driver=${CHROMEWEBDRIVER:+$CHROMEWEBDRIVER/}chromedriver
command -v "$driver" >/dev/null || fail "no chromedriver: $driver"
"$driver" --version

# Port 0: chromedriver picks a free one and prints it.
"$driver" --port=0 >"$work/driver.log" 2>&1 &
pid=$!
port=
for ((i = 0; i < 100; i++)); do
	port=$(sed -nE 's/.*started successfully on port ([0-9]+).*/\1/p' "$work/driver.log")
	[[ -z $port ]] || break
	kill -0 "$pid" 2>/dev/null || break
	sleep 0.1
done
[[ -n $port ]] || fail "chromedriver does not start: $(cat "$work/driver.log")"

out=$(cd "$repo" && SHELF_CHROMEDRIVER_PORT=$port \
	go test -count=1 -timeout 5m -v -run '^TestBrowser$' ./cmd/shelf 2>&1)
code=$?
printf '%s\n' "$out"
# A skipped test, or none at all, also exits 0.
if [[ $code -ne 0 || $out != *'--- PASS: TestBrowser ('* ]]; then
	fail "TestBrowser: $out"
fi
echo "ok   no script in a user's file runs in Chrome"
