#!/usr/bin/env bash
# check-dev-stack.sh starts the development stack (deploy/dev) and checks that
# it works and that only the stand-in reaches Shelf (E01-REQ-40, threat S1):
#   - https://localhost/healthz answers 200 through the stand-in, and the files
#     port 404 without a viewing link;
#   - the stand-in prints its marker;
#   - Shelf logs no ERROR line and has made its live audit file, so it can write
#     its state directory (E01-REQ-51);
#   - alice signs in and sees exactly her folders, with one audit line in the
#     file and one on stdout; an unlisted login gets 403 and one refusal line
#     (E01-REQ-13, E01-REQ-14, E01-REQ-21);
#   - alice's folders list their sample files (E01-REQ-23), in the same session,
#     and a search finds one, but not in another folder (E01-REQ-29,
#     E01-REQ-30);
#   - the sample photo opens from the listing and from a search: its page leads
#     back in the same order, and its viewing link gives the file on the files
#     port, and a range of it, but not once it is altered (E02-REQ-01,
#     E02-REQ-05, E02-REQ-11, E02-REQ-25);
#   - the sample photo's thumbnail comes through the proxy as a JPEG image, and
#     not once its link is altered, and two requests for it leave one entry in
#     Shelf's state directory (E02-REQ-32, E02-REQ-42, E02-REQ-45);
#   - with --local, nothing answers on 127.0.0.1, where tailscaled forwards
#     tailnet connections in production;
#   - a client on another address gets "connection refused" from Shelf's app
#     listener, even with a forged identity header, and that adds no audit
#     line, while the public ports answer it, by design.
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

# want_home CURL... URL: alice's home page, with exactly her folders. It keeps
# her session cookie for the checks after it.
want_home() {
	local body links
	body=$("$@" -c "$work/cookies" -w '\nstatus %{http_code}\n' 2>&1)
	links=$(grep -oE '"/browse/[^"]*"' <<<"$body" | tr '\n' ' ')
	if [[ $body == *$'\nstatus 200' && $links == '"/browse/photos" "/browse/documents" ' ]]; then
		ok "alice signs in and sees exactly photos and documents"
	else
		fail "alice's home page is wrong, with links ${links:-none}: $body"
	fi
}

# want_listing CURL... ORIGIN: alice's folders list the sample files, with their
# sizes. It is her want_home session, so it adds no audit line.
want_listing() {
	local origin=${*: -1} folder file body size
	for file in photos/gradient.png documents/welcome.txt; do
		folder=${file%%/*}
		body=$("${@:1:$#-1}" -b "$work/cookies" -w '\nstatus %{http_code}\n' "$origin/browse/$folder?sort=time&dir=desc" 2>&1)
		size=$(stat -c %s "$repo/deploy/dev/sample/$file")
		if [[ $size -ge 1000 ]]; then size=$(awk -v n="$size" 'BEGIN { printf "%.1f k", n / 1000 }'); else size+=" "; fi
		if [[ $body == *$'\nstatus 200' && $body == *"<td><a href=\"/view/$file?sort=time&amp;dir=desc\">${file#*/}</a></td><td>file</td><td>${size}B</td>"* ]]; then
			ok "alice's listing of $folder shows ${file#*/}"
		else
			fail "alice's listing of $folder lacks ${file#*/} with its size: $body"
		fi
	done
}

# want_search CURL... ORIGIN: a search of documents finds its sample file, in
# another case, and one of photos does not. It is also her want_home session.
want_search() {
	local origin=${*: -1} folder body
	local row='<tr><td><a href="/view/documents/welcome.txt">welcome.txt</a></td><td>file</td><td><a href="/browse/documents">documents</a></td></tr>'
	for folder in documents photos; do
		body=$("${@:1:$#-1}" -b "$work/cookies" -w '\nstatus %{http_code}\n' "$origin/search/$folder?q=WELCOME" 2>&1)
		if [[ $body == *$'\nstatus 200' && $folder == documents && $body == *"$row"* ]]; then
			ok "alice's search of documents finds welcome.txt"
		elif [[ $body == *$'\nstatus 200' && $folder == photos && $body == *"No names found"* ]]; then
			ok "alice's search of photos finds nothing from documents"
		else
			fail "alice's search of $folder is wrong: $body"
		fi
	done
}

# want_photo CURL... ORIGIN: the sample photo opens from a sorted listing and
# from a search, in the want_home session. The files port gets no cookie.
want_photo() {
	local origin=${*: -1} from order view body link got
	local -a get=("${@:1:$#-1}")
	for from in 'browse/photos?sort=size&dir=desc' 'search/photos?q=GRADIENT'; do
		order=
		[[ $from != browse/* ]] || order='?sort=size&amp;dir=desc'
		view=$("${get[@]}" -b "$work/cookies" "$origin/$from" 2>&1 | grep -oE '"/view/photos/gradient\.png[^"]*"' | sort -u | tr -d '"')
		if [[ $view != "/view/photos/gradient.png$order" ]]; then
			fail "$from links to ${view:-no photo}, want /view/photos/gradient.png$order"
			continue
		fi
		body=$("${get[@]}" -b "$work/cookies" -w '\nstatus %{http_code}\n' "$origin$(sed 's/&amp;/\&/g' <<<"$view")" 2>&1)
		link=$(grep -oE 'src="https://localhost:8443/f/[A-Za-z0-9_-]+"' <<<"$body" | cut -d'"' -f2)
		if [[ $body == *$'\nstatus 200' && -n $link && $body == *"href=\"/browse/photos$order\""* ]]; then
			ok "$from opens the photo's page, which leads back in the same order"
		else
			fail "$from: the photo's page is wrong: $body"
			continue
		fi
		rm -f "$work/photo"
		if "${get[@]}" -f -o "$work/photo" "$link" 2>"$work/err" && cmp -s "$work/photo" "$repo/deploy/dev/sample/photos/gradient.png"; then
			ok "its viewing link gives the photo"
		else
			fail "its viewing link does not give the photo: $(cat "$work/err")"
		fi
		rm -f "$work/photo"
		got=$("${get[@]}" -r 100-299 -o "$work/photo" -w '%{http_code}' "$link" 2>"$work/err")
		if [[ $got == 206 ]] && cmp -s "$work/photo" <(tail -c +101 "$repo/deploy/dev/sample/photos/gradient.png" | head -c 200); then
			ok "its viewing link gives a range of the photo: 206"
		else
			fail "its viewing link does not give bytes 100 to 299 of the photo: ${got:-nothing}: $(cat "$work/err")"
		fi
		want_status "an altered viewing link" 404 "${get[@]}" "${link/\/f\/A//f/B}"
	done
}

# want_thumb CURL... ORIGIN: the listing's thumbnail of the sample photo, twice,
# with one entry in Shelf's cache after both. It is also her want_home session.
# The caller defines thumb_files, which lists the cache's folder.
want_thumb() {
	local origin=${*: -1} link got i
	local -a get=("${@:1:$#-1}")
	link=$("${get[@]}" -b "$work/cookies" "$origin/browse/photos?view=grid" 2>&1 | grep -oE 'src="https://localhost:8443/f/[A-Za-z0-9_-]+/thumb"' | cut -d'"' -f2)
	if [[ -z $link || $link == *$'\n'* ]]; then
		fail "the listing of photos should have one thumbnail: ${link:-none}"
		return
	fi
	for i in first second; do
		rm -f "$work/thumb"
		got=$("${get[@]}" -o "$work/thumb" -w '%{http_code} %{content_type}' "$link" 2>"$work/err")
		if [[ $got == '200 image/jpeg' && $(head -c 3 "$work/thumb" | od -An -tx1) == ' ff d8 ff' ]]; then
			ok "the photo's thumbnail, the $i time: $got"
		else
			fail "the photo's thumbnail, the $i time: ${got:-nothing}: $(cat "$work/err")"
		fi
	done
	got=$(thumb_files)
	if [[ $got =~ ^[0-9a-f]{64}$ ]]; then
		ok "the thumbnail cache in the state directory has one entry"
	else
		fail "the thumbnail cache in the state directory should have one entry: ${got:-none}"
	fi
	want_status "an altered link to the thumbnail" 404 "${get[@]}" "${link/\/f\/A//f/B}"
}

# want_audit WHEN SIGNED_IN REFUSED: the audit lines so far, in the file and on
# stdout: SIGNED_IN for alice, REFUSED for mallory, and no others. The caller
# defines audit_file and shelf_log, which print the file and Shelf's log.
want_audit() {
	local when=$1 signed_in=$2 refused=$3 what lines got i
	for what in file stdout; do
		for ((i = 0; i < 5; i++)); do # Docker's log can lag
			[[ $i -eq 0 ]] || sleep 1
			if [[ $what == file ]]; then
				lines=$(audit_file)
			else
				lines=$(shelf_log | grep -F '"msg":"audit"')
			fi
			got="$(grep -c . <<<"$lines")"
			got+=" $(grep -c '"sub":"alice@example.com".*"action":"sign-in".*"result":"ok"' <<<"$lines")"
			got+=" $(grep -c '"sub":"mallory@example.com".*"action":"sign-in".*"result":"refused"' <<<"$lines")"
			[[ $got == "$((signed_in + refused)) $signed_in $refused" ]] && break
		done
		if [[ $i -lt 5 ]]; then
			ok "$when: the audit $what has $signed_in sign-in and $refused refusal"
		else
			fail "$when: the audit $what should have $signed_in sign-in and $refused refusal: $lines"
		fi
	done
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

	cid=$("${compose[@]}" ps -q shelf)
	shelf_log() { "${compose[@]}" logs --no-color shelf 2>&1; }
	audit_file() {
		rm -f "$work/audit.jsonl"
		docker cp "$cid:/config/state/audit/audit.jsonl" "$work/audit.jsonl" >/dev/null 2>&1 && cat "$work/audit.jsonl"
	}
	thumb_files() {
		rm -rf "$work/thumbs"
		docker cp "$cid:/config/state/thumbs" "$work/thumbs" >/dev/null 2>&1 && ls -A "$work/thumbs"
	}

	want_no_errors "$(shelf_log)"
	if out=$(docker cp "$cid:/config/state/audit/audit.jsonl" "$work/audit.jsonl" 2>&1) && [[ -f $work/audit.jsonl ]]; then
		ok "the live audit file is in Shelf's state directory"
	else
		fail "no live audit file in Shelf's state directory: $out"
	fi

	want_home curl "${curl_args[@]}" https://localhost/
	want_listing curl "${curl_args[@]}" https://localhost
	want_search curl "${curl_args[@]}" https://localhost
	want_photo curl "${curl_args[@]}" https://localhost
	want_thumb curl "${curl_args[@]}" https://localhost
	want_audit "after alice's requests" 1 0
	if ! STANDIN_LOGIN=mallory@example.com STANDIN_NAME=Mallory "${compose[@]}" up --detach --no-deps standin >"$work/up.log" 2>&1 ||
		! wait_ready curl "${curl_args[@]}" https://localhost/healthz; then
		fail "the stand-in did not start again as mallory: $(cat "$work/up.log")"
	else
		want_status "an unlisted login" 403 curl "${curl_args[@]}" https://localhost/
		want_audit "after mallory's request" 1 1
	fi

	ports=$(docker port "$cid" | LC_ALL=C sort)
	if [[ $ports == $'443/tcp -> 127.0.0.1:443\n8443/tcp -> 127.0.0.1:8443' ]]; then
		ok "the host ports are bound to 127.0.0.1 only"
	else
		fail "the host ports are not exactly 443 and 8443 on 127.0.0.1: $ports"
	fi

	# The other container: the stack's own Go image, which has curl.
	image=$(awk '$1 == "FROM" && $2 ~ /^golang:/ { print $2; exit }' "$repo/deploy/Dockerfile")
	network=shelf-dev-check_default
	local -a other=(docker run --rm --network "$network" --entrypoint curl "$image" "${curl_args[@]}")
	if ! docker pull --quiet "$image" >/dev/null; then
		fail "cannot pull $image for the second container"
	else
		want_status "another container, the stand-in's app port" 200 "${other[@]}" https://shelf/healthz
		want_status "another container, the stand-in's files port" 404 "${other[@]}" https://shelf:8443/
		want_refused "another container, Shelf's app listener, forged login" "${other[@]}" http://shelf:8080/
		want_audit "after the refused connection" 1 1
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
	# Shelf's own files listener has on 127.0.0.2.
	mkdir -p "$work/config/state"
	{
		echo "app_port = $port"
		sed "s|\"/data/|\"$repo/deploy/dev/sample/|" "$repo/deploy/dev/shelf.toml"
	} >"$work/config/shelf.toml"
	chmod 0644 "$work/config/shelf.toml"

	"$work/shelf" -config "$work/config/shelf.toml" >"$work/shelf.log" 2>&1 &
	pids+=($!)
	start_standin() { # LOGIN
		# With one address, let the stand-in find it, as it does in the stack.
		STANDIN_LOGIN=$1 STANDIN_APP_PORT=$port \
			STANDIN_BIND=$([[ ${#addrs[@]} -eq 1 ]] || echo "$addr") \
			"$work/standin" >"$work/standin.log" 2>&1 &
		pids[1]=$!
	}
	start_standin alice@example.com
	shelf_log() { cat "$work/shelf.log"; }
	audit_file() { cat "$work/config/state/audit/audit.jsonl"; }
	thumb_files() { ls -A "$work/config/state/thumbs"; }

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
	want_status "Shelf's app listener on 127.0.0.2 (control)" 200 curl "${curl_args[@]}" http://127.0.0.2:8080/healthz

	want_home "${own[@]}" "https://localhost:$port/"
	want_listing "${own[@]}" "https://localhost:$port"
	want_search "${own[@]}" "https://localhost:$port"
	want_photo "${own[@]}" "https://localhost:$port"
	want_thumb "${own[@]}" "https://localhost:$port"
	want_audit "after alice's requests" 1 0
	kill "${pids[1]}" && wait "${pids[1]}" 2>/dev/null
	start_standin mallory@example.com
	if ! wait_ready "${own[@]}" "https://localhost:$port/healthz"; then
		fail "the stand-in did not start again as mallory: $(cat "$work/standin.log")"
	else
		want_status "an unlisted login" 403 "${own[@]}" "https://localhost:$port/"
		want_audit "after mallory's request" 1 1
	fi
	want_refused "Shelf's app listener on $addr, forged login" curl "${curl_args[@]}" "http://$addr:8080/"
	want_refused "Shelf's app port on 127.0.0.1, forged login" curl "${curl_args[@]}" http://127.0.0.1:8080/
	want_refused "Shelf's files port on 127.0.0.1, forged login" curl "${curl_args[@]}" http://127.0.0.1:8443/
	want_audit "after the refused connections" 1 1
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
