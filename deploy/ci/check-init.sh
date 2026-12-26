#!/bin/sh
# check-init.sh runs deploy/init.sh against stub programs, with no Docker and no
# tailnet, and checks (E01-REQ-34, E01-REQ-35, INV-11):
#   - signed out: the sign-in link reaches the log, both programs keep running,
#     and Serve is set only after the sign-in, 443 then 8443;
#   - already signed in: no sign-in, and both Serve ports set again;
#   - a setup command that fails, or exits 0 with nothing set, is tried again;
#   - when either program ends, in any way, the other is stopped and the init
#     exits 1;
#   - SIGTERM stops both and the init exits 0, also while signed out;
#   - a program that ignores SIGTERM is killed, before Docker would do it.
#
# Usage: deploy/ci/check-init.sh
# It is plain sh, so that check-image.sh can also run it in the image, where sh
# is the busybox ash that runs the init there. Prints ok or FAIL per check, and
# exits non-zero on any FAIL.
set -u

here=$(cd "$(dirname "$0")" && pwd)
init=$here/../init.sh
work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-init.XXXXXX") || { echo "FAIL mktemp"; exit 1; }

fails=0
ok() { echo "ok   $*"; }
fail() {
	echo "FAIL $*"
	fails=$((fails + 1))
	[ "${GITHUB_ACTIONS-}" != true ] || echo "::error::check-init: $1"
}

cleanup() {
	for f in "$work"/*/*.pid; do
		[ ! -e "$f" ] || kill -KILL "$(cat "$f")" 2>/dev/null
	done
	sleep 1.2 # for the stubs' own sleeps to end
	rm -rf "$work"
}
trap cleanup EXIT

# --- The stubs. Each reads its case's folder, DIR, for what to do. -----------

# A long-running program: records its start and how it stops.
cat >"$work/daemon" <<'STUB'
#!/bin/sh
name=$(basename "$0") dir=$(dirname "$0")
echo $$ >"$dir/$name.pid"
echo "$name $* logs=${TS_LOGS_DIR-}" >>"$dir/calls"
[ ! -e "$dir/$name.exits" ] || exit "$(cat "$dir/$name.exits")"
if [ -e "$dir/$name.ignores-term" ]; then
	trap '' TERM
else
	trap 'echo "$name stopped" >>"$dir/calls"; exit 0' TERM
fi
while :; do
	sleep 1 &
	wait $!
done
STUB

# The tailscale command. The files backend and serve hold tailscaled's state.
cat >"$work/tailscale" <<'STUB'
#!/bin/sh
dir=$(dirname "$0")
backend=$(cat "$dir/backend")
# once FILE: whether FILE exists, removing it.
once() { [ -e "$dir/$1" ] && rm "$dir/$1"; }
case "$*" in
'status --json --peers=false')
	[ -n "$backend" ] || exit 1
	printf '{\n  "Version": "stub",\n  "BackendState": "%s",\n  "AuthURL": ""\n}\n' "$backend"
	;;
up)
	echo up >>"$dir/calls"
	echo $$ >"$dir/up.pid" # it outlives the init, so cleanup stops it
	if once up-fails; then echo "stub: up failed" >&2; exit 1; fi
	printf '\nTo authenticate, visit:\n\n\thttps://login.example/a/stub\n\n' >&2
	while [ ! -e "$dir/signed-in" ]; do sleep 0.1; done
	echo Running >"$dir/backend"
	;;
'serve --bg --https='*)
	echo "$*" >>"$dir/calls"
	if [ "$backend" != Running ]; then echo "Logged out." >&2; exit 1; fi
	if once serve-fails; then echo "stub: serve failed" >&2; exit 1; fi
	# The tailnet does not allow HTTPS yet: a link, and exit code 0.
	if once serve-not-enabled; then echo "https://login.example/f/serve"; exit 0; fi
	echo "$4" >>"$dir/serve"
	;;
'serve status --json')
	[ ! -e "$dir/serve" ] || sed 's/.*/          "Proxy": "&"/' "$dir/serve"
	;;
*) echo "unexpected: tailscale $*" >>"$dir/calls"; exit 2 ;;
esac
STUB

# --- Helpers -----------------------------------------------------------------

# value NAME VALUE: set NAME in the case's copy of the init.
value() {
	sed "s|^$1=[^ ]*|$1=$2|" "$dir/init.sh" >"$dir/init.new"
	if ! grep -q "^$1=$2\( \|\$\)" "$dir/init.new"; then
		fail "init.sh has no line $1=…, so it cannot be tested"
		exit 1
	fi
	mv "$dir/init.new" "$dir/init.sh"
}

# new_case NAME BACKEND: a folder with the stubs and a copy of the init.
new_case() {
	name=$1 dir=$work/$1
	mkdir "$dir"
	cp "$work/daemon" "$dir/tailscaled"
	cp "$work/daemon" "$dir/shelf"
	cp "$work/tailscale" "$dir/tailscale"
	chmod +x "$dir/tailscaled" "$dir/shelf" "$dir/tailscale"
	echo "$2" >"$dir/backend"
	: >"$dir/calls"
	cp "$init" "$dir/init.sh"
	value shelf "$dir/shelf"
	value tailscaled "$dir/tailscaled"
	value tailscale "$dir/tailscale"
	value retry_after 1
	value stop_within 3
}

start() {
	(
		# shellcheck disable=SC2016 # the inner sh expands these
		sh -c 'echo $$ >"$0/init.pid"; exec sh "$0/init.sh"' "$dir" >"$dir/log" 2>&1
		echo $? >"$dir/code"
	) &
	within 5 started || problem "the init did not start both programs"
}
started() { [ -e "$dir/tailscaled.pid" ] && [ -e "$dir/shelf.pid" ]; }

# within SECONDS COMMAND...: whether COMMAND succeeds in that time.
within() {
	tries=$(($1 * 10))
	shift
	while ! "$@"; do
		[ $tries -gt 0 ] || return 1
		tries=$((tries - 1))
		sleep 0.1
	done
}

logged() { grep -qF -- "$1" "$dir/log"; }
called() { grep -qxF -- "$1" "$dir/calls"; }
running() { [ ! -e "$dir/code" ] && kill -0 "$(cat "$dir/tailscaled.pid")" && kill -0 "$(cat "$dir/shelf.pid")"; }
gone() { ! kill -0 "$(cat "$dir/$1.pid")" 2>/dev/null; }
signal() { kill "-$1" "$(cat "$dir/$2.pid")"; }

problems=
problem() { problems="$problems; $*"; }
want() { "$@" || problem "not so: $*"; }
want_in() { within "$@" || problem "not within $1 s: $*"; }
want_code() {
	if ! within 8 test -s "$dir/code"; then
		problem "the init did not exit"
	elif [ "$(cat "$dir/code")" != "$1" ]; then
		problem "exit code $(cat "$dir/code"), want $1"
	fi
}
# want_calls LINES: the calls of the tailscale command, in order.
want_calls() {
	got=$(grep -E '^(up|serve|unexpected)' "$dir/calls")
	[ "$got" = "$1" ] || problem "tailscale calls: $got"
}

# done_with WHAT: report the case.
done_with() {
	if [ -z "$problems" ]; then
		ok "$name: $1"
	else
		fail "$name: ${problems#; }"
		sed 's/^/    log: /' "$dir/log"
		sed 's/^/    call: /' "$dir/calls"
	fi
	problems=
	[ -s "$dir/code" ] || kill -TERM "$(cat "$dir/init.pid")"
}

serve_443='serve --bg --https=443 http://127.0.0.2:8080'
serve_8443='serve --bg --https=8443 http://127.0.0.2:8443'
both="$serve_443
$serve_8443"
is_set="Tailscale Serve sends port 443"

# --- The cases ---------------------------------------------------------------

new_case signed-out NeedsLogin
start
want_in 5 logged https://login.example/a/stub
sleep 1
want running
want_calls up
want called "tailscaled --tun=userspace-networking --statedir=/config/tailscale --socket=/var/run/tailscale/tailscaled.sock logs=/config/tailscale"
want called "shelf  logs="
touch "$dir/signed-in"
want_in 5 logged "$is_set"
want_calls "up
$both"
sleep 1.5
want running
done_with "the log shows the link; after the sign-in, 443 and 8443 are set, and both programs keep running"

new_case signed-in ''
start
sleep 1.5 # tailscaled does not answer at first
echo NoState >"$dir/backend"
sleep 1.5
echo Running >"$dir/backend"
want_in 5 logged "$is_set"
want_calls "$both"
want running
done_with "no sign-in, and both ports are set again"

new_case retry NeedsLogin
touch "$dir/up-fails" "$dir/serve-fails" "$dir/serve-not-enabled" "$dir/signed-in"
start
want_in 15 logged "$is_set"
want_calls "up
up
$serve_443
$both
$both"
want running
done_with "a failed sign-in, a failed serve and a serve that set nothing are each tried again"

for victim in tailscaled shelf; do
	[ $victim = shelf ] && other=tailscaled || other=shelf
	new_case "kill-$victim" Running
	start
	want_in 5 logged "$is_set"
	signal KILL $victim
	want_code 1
	want called "$other stopped"
	want logged "$victim ended with code 137"
	done_with "$other is stopped and the init exits 1"

	for code in 0 1; do
		new_case "$victim-exits-$code" NeedsLogin
		echo $code >"$dir/$victim.exits"
		start
		want_code 1
		want called "$other stopped"
		want logged "$victim ended with code $code"
		done_with "$other is stopped and the init exits 1"
	done
done

for backend in Running NeedsLogin; do
	new_case "sigterm-$backend" $backend
	start
	want_in 5 test -s "$dir/calls"
	sleep 1
	signal TERM init
	want_code 0
	want called "tailscaled stopped"
	want called "shelf stopped"
	done_with "SIGTERM stops both and the init exits 0"
done

new_case ignores-sigterm Running
touch "$dir/shelf.ignores-term"
start
want_in 5 logged "$is_set"
signal TERM init
want_code 1
want called "tailscaled stopped"
want logged "killing"
want_in 3 gone shelf
done_with "a program that ignores SIGTERM is killed"

if [ $fails -ne 0 ]; then
	echo "$fails check(s) FAILED"
	exit 1
fi
echo "all init checks ok"
