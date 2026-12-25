#!/usr/bin/env bash
# check-dev-stack.sh starts the development stack (deploy/dev) and checks that
# it works and that only the stand-in reaches Shelf (E01-REQ-40, threat S1):
#   - https://localhost/healthz answers 200 through the stand-in, and the files
#     port 404 (it has no routes yet);
#   - the stand-in prints its marker;
#   - Shelf logs no ERROR line and has made its live audit file, so it can write
#     its state directory (E01-REQ-51);
#   - a client on another address gets "connection refused" from Shelf's app
#     listener, even with a forged identity header, while the public ports
#     answer it, by design.
#
# Usage:
#   deploy/ci/check-dev-stack.sh          needs Docker with Compose, and host
#                                         ports 443 and 8443 free
#   deploy/ci/check-dev-stack.sh --local  needs no Docker
# With Docker it runs compose.yaml as a project of its own, dials Shelf from a
# second container, checks that the host ports are bound to 127.0.0.1 only and
# runs check-release-exclusion.sh on the stack's Shelf binary. It removes the
# stack at the end.
# --local runs the release-built Shelf and the stand-in as two processes, which
# share this machine's network as the containers share theirs, and dials the
# machine's own address. It does not test the Dockerfiles or compose.yaml.
#
# Prints ok or FAIL per check, and exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
marker=SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION

fails=0
ok()   { printf 'ok   %s\n' "$*"; }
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

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-dev-stack.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
pids=()
compose=()
cleanup() {
	if [[ ${#pids[@]} -gt 0 ]]; then
		kill "${pids[@]}" 2>/dev/null
		wait "${pids[@]}" 2>/dev/null
	fi
	if [[ ${#compose[@]} -gt 0 ]]; then
		"${compose[@]}" down --volumes --remove-orphans --rmi local >/dev/null 2>&1 ||
			echo "warning: could not remove the shelf-dev-check stack" >&2
	fi
	rm -rf "$work"
}
trap cleanup EXIT

# The stand-in's certificate is self-signed and new at each start, so -k.
curl_args=(-sS -k --noproxy '*' --connect-timeout 5 --max-time 10)

# want_status WHAT STATUS CURL... URL
want_status() {
	local what=$1 want=$2 got
	shift 2
	got=$("$@" -o /dev/null -w '%{http_code}' 2>"$work/err")
	if [[ $got == "$want" ]]; then
		ok "$what: $got"
	else
		fail "$what: got ${got:-nothing}, want $want: $(cat "$work/err")"
	fi
}

# want_refused WHAT CURL... URL: with a forged identity header.
want_refused() {
	local what=$1 out code
	shift
	out=$("$@" -v -H 'Tailscale-User-Login: mallory@example.com' 2>&1)
	code=$?
	if [[ $code -eq 7 && $out == *"Connection refused"* ]]; then
		ok "$what: connection refused"
	else
		fail "$what: want connection refused, got curl exit $code: $out"
	fi
}

# wait_ready CURL... URL: wait up to a minute for 200.
wait_ready() {
	local i
	for ((i = 0; i < 60; i++)); do
		[[ $("$@" -o /dev/null -w '%{http_code}' 2>/dev/null) == 200 ]] && return 0
		sleep 1
	done
	return 1
}

# want_marker LOG
want_marker() {
	if grep -qF "$marker" <<<"$1"; then
		ok "the stand-in's log has its marker"
	else
		fail "the stand-in's log lacks $marker: $1"
	fi
}

# want_no_errors LOG: Shelf's log.
want_no_errors() {
	local errors
	if ! grep -qF '"msg":"shelf ready"' <<<"$1"; then
		fail "Shelf's log lacks its ready line, so it proves nothing: $1"
	elif errors=$(grep -F '"level":"ERROR"' <<<"$1"); then
		fail "Shelf logged an error: $errors"
	else
		ok "Shelf logs no error"
	fi
}

with_docker() {
	local cid ports image network out
	if ! docker compose version >/dev/null 2>&1; then
		fail "docker compose is not available; --local needs no Docker"
		return
	fi
	compose=(docker compose -p shelf-dev-check -f "$repo/deploy/dev/compose.yaml")
	if ! "${compose[@]}" up --build --detach 2>&1 | tee "$work/up.log"; then
		fail "docker compose up failed:"$'\n'"$(tail -n 25 "$work/up.log")"$'\n'"$("${compose[@]}" logs --no-color 2>&1 | tail -n 25)"
		return
	fi
	if ! wait_ready curl "${curl_args[@]}" https://localhost/healthz; then
		fail "https://localhost/healthz never answered 200:"$'\n'"$("${compose[@]}" ps --all 2>&1)"$'\n'"$("${compose[@]}" logs --no-color 2>&1 | tail -n 25)"
		return
	fi

	want_status "app port, https://localhost/healthz" 200 curl "${curl_args[@]}" https://localhost/healthz
	want_status "files port, https://localhost:8443/" 404 curl "${curl_args[@]}" https://localhost:8443/
	want_marker "$("${compose[@]}" logs --no-color standin 2>&1)"

	want_no_errors "$("${compose[@]}" logs --no-color shelf 2>&1)"

	cid=$("${compose[@]}" ps -q shelf)
	if out=$(docker cp "$cid:/config/state/audit/audit.jsonl" "$work/audit.jsonl" 2>&1) && [[ -f $work/audit.jsonl ]]; then
		ok "the live audit file is in Shelf's state directory"
	else
		fail "no live audit file in Shelf's state directory: $out"
	fi
	ports=$(docker port "$cid" | LC_ALL=C sort)
	if [[ $ports == $'443/tcp -> 127.0.0.1:443\n8443/tcp -> 127.0.0.1:8443' ]]; then
		ok "the host ports are bound to 127.0.0.1 only"
	else
		fail "the host ports are not exactly 443 and 8443 on 127.0.0.1: $ports"
	fi

	# The other container: the stack's own Go image, which has curl.
	image=$(awk '$1 == "FROM" && $2 ~ /^golang:/ { print $2; exit }' "$repo/deploy/dev/shelf.Dockerfile")
	network=shelf-dev-check_default
	local -a other=(docker run --rm --network "$network" --entrypoint curl "$image" "${curl_args[@]}")
	if ! docker pull --quiet "$image" >/dev/null; then
		fail "cannot pull $image for the second container"
	else
		want_status "another container, the stand-in's app port" 200 "${other[@]}" https://shelf/healthz
		want_status "another container, the stand-in's files port" 404 "${other[@]}" https://shelf:8443/
		want_refused "another container, Shelf's app listener, forged login" "${other[@]}" http://shelf:8080/healthz
	fi

	if ! docker cp "$cid:/shelf" "$work/shelf"; then
		fail "cannot copy the Shelf binary out of the stack"
	elif out=$("$repo/deploy/ci/check-release-exclusion.sh" "$work/shelf" 2>&1); then
		printf '%s\n' "$out"
		ok "check-release-exclusion.sh passes on the stack's Shelf binary"
	else
		printf '%s\n' "$out"
		fail "check-release-exclusion.sh fails on the stack's Shelf binary:"$'\n'"$(grep '^FAIL' <<<"$out")"
	fi
}

locally() {
	local addr port=18443 i
	local -a addrs=()
	mapfile -t addrs < <(hostname -I | tr ' ' '\n' | grep -E '^[0-9.]+$')
	if [[ ${#addrs[@]} -eq 0 ]]; then
		fail "this machine has no non-loopback IPv4 address"
		return
	fi
	addr=${addrs[0]}

	if ! "$repo/deploy/ci/build-release.sh" "$work/shelf" ||
		! (cd "$repo/deploy/dev/standin" && CGO_ENABLED=0 GOWORK=off go build -o "$work/standin" .); then
		fail "a build failed"
		return
	fi
	# The dev config, with this checkout's sample folders. The app's public port
	# is a high one, as 443 may need root; the files port stays 8443, the number
	# Shelf's own files listener has on 127.0.0.1.
	mkdir -p "$work/config/state"
	{
		echo "app_port = $port"
		sed "s|\"/data/|\"$repo/deploy/dev/sample/|" "$repo/deploy/dev/shelf.toml"
	} >"$work/config/shelf.toml"
	chmod 0644 "$work/config/shelf.toml"

	"$work/shelf" -config "$work/config/shelf.toml" >"$work/shelf.log" 2>&1 &
	pids+=($!)
	# With one address, let the stand-in find it, as it does in the stack.
	STANDIN_LOGIN=alice@example.com STANDIN_NAME='Alice Example' STANDIN_APP_PORT=$port \
		STANDIN_BIND=$([[ ${#addrs[@]} -eq 1 ]] || echo "$addr") \
		"$work/standin" >"$work/standin.log" 2>&1 &
	pids+=($!)

	local -a own=(curl "${curl_args[@]}" --resolve "localhost:$port:$addr" --resolve "localhost:8443:$addr")
	if ! wait_ready "${own[@]}" "https://localhost:$port/healthz"; then
		fail "https://localhost:$port/healthz never answered 200:"$'\n'"$(cat "$work/shelf.log" "$work/standin.log")"
		return
	fi
	for i in "${pids[@]}"; do
		# Something else could hold the ports and answer.
		kill -0 "$i" 2>/dev/null || fail "Shelf or the stand-in stopped:"$'\n'"$(cat "$work/shelf.log" "$work/standin.log")"
	done

	want_status "app port, https://localhost:$port/healthz" 200 "${own[@]}" "https://localhost:$port/healthz"
	want_status "files port, https://localhost:8443/" 404 "${own[@]}" https://localhost:8443/
	want_marker "$(cat "$work/standin.log")"
	want_no_errors "$(cat "$work/shelf.log")"
	if [[ -f $work/config/state/audit/audit.jsonl ]]; then
		ok "the live audit file is in Shelf's state directory"
	else
		fail "no live audit file in Shelf's state directory"
	fi
	want_status "Shelf's app listener on 127.0.0.1 (control)" 200 curl "${curl_args[@]}" http://127.0.0.1:8080/healthz
	want_refused "Shelf's app listener on $addr, forged login" curl "${curl_args[@]}" "http://$addr:8080/healthz"
}

case ${1:-} in
'') with_docker ;;
--local) locally ;;
*) echo "usage: check-dev-stack.sh [--local]" >&2; exit 2 ;;
esac

if [[ $fails -ne 0 ]]; then
	printf '%d check(s) FAILED\n' "$fails"
	exit 1
fi
echo "all dev stack checks ok"
