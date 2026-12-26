#!/bin/sh
# init.sh is PID 1 in Shelf's container (AD-2). It starts tailscaled and Shelf.
# When either one ends, for any reason, it stops the other and exits 1, so the
# container ends (INV-11). On SIGTERM it stops both and exits 0. It never
# restarts anything: that is Docker's job.
#
# Beside them it sets up Tailscale: it asks for sign-in if needed, then maps
# the two Serve ports. If that fails, it logs and tries again, and the container
# keeps running. Until Serve is set, nothing reaches Shelf.
#
# The shell is busybox ash. Its `wait -n` does not dependably return when the
# first child ends, so this script does not use it. deploy/ci/check-init.sh
# tests this file, and replaces the values below by name.
set -u

shelf=/shelf
tailscaled=/usr/local/bin/tailscaled
tailscale=/usr/local/bin/tailscale
tailscale_dir=/config/tailscale
socket=/var/run/tailscale/tailscaled.sock # the tailscale command's default
retry_after=15                            # seconds, after a failed setup command
stop_within=8                             # seconds; Docker kills after 10

# Shelf listens on 127.0.0.2, not 127.0.0.1, because tailscaled forwards every
# tailnet port that Serve does not handle to 127.0.0.1 (threat S1).
app_target=http://127.0.0.2:8080
files_target=http://127.0.0.2:8443

log() { echo "init: $*"; }

# backend_state prints tailscaled's state, or nothing if it does not answer.
backend_state() {
	"$tailscale" status --json --peers=false 2>/dev/null |
		sed -n 's/.*"BackendState": *"\([^"]*\)".*/\1/p'
}

# sign_in returns once this device is signed in.
sign_in() {
	while :; do
		case $(backend_state) in
		Running | Starting) return ;;
		'' | NoState) sleep 1 ;; # tailscaled is still starting
		*)
			log "Tailscale is not signed in. To sign in, open the link below."
			# Prints the link and waits. If the device is signed in after all,
			# it changes nothing.
			"$tailscale" up && continue
			log "tailscale up failed; trying again in $retry_after s"
			sleep "$retry_after"
			;;
		esac
	done
}

# serve_is_set checks the result: while the tailnet does not allow HTTPS,
# `tailscale serve` can print a link and exit 0 with nothing set.
serve_is_set() {
	set -- "$("$tailscale" serve status --json 2>/dev/null)"
	case $1 in *"\"$app_target\""*) ;; *) return 1 ;; esac
	case $1 in *"\"$files_target\""*) ;; *) return 1 ;; esac
}

set_up_tailscale() {
	sign_in
	until "$tailscale" serve --bg --https=443 "$app_target" &&
		"$tailscale" serve --bg --https=8443 "$files_target" &&
		serve_is_set; do
		log "Tailscale Serve is not set up yet; trying again in $retry_after s"
		sleep "$retry_after"
		sign_in # it may have been signed out meanwhile
	done
	log "Tailscale Serve sends port 443 to the app and port 8443 to the files listener"
}

# alive PID: whether a child runs. The shell collects an ended child in any
# `wait`, and its PID is gone from then on.
alive() { kill -0 "$1" 2>/dev/null; }

stopping=
trap 'stopping=1' TERM INT HUP QUIT

# Without TS_LOGS_DIR, tailscaled writes its log settings to the home directory.
TS_LOGS_DIR=$tailscale_dir "$tailscaled" --tun=userspace-networking \
	--statedir="$tailscale_dir" --socket="$socket" &
tailscaled_pid=$!
"$shelf" &
shelf_pid=$!
set_up_tailscale &
setup_pid=$!

# A signal ends the inner wait at once.
while [ -z "$stopping" ] && alive "$tailscaled_pid" && alive "$shelf_pid"; do
	sleep 1 &
	wait $!
done

code=0
if [ -n "$stopping" ]; then
	log "asked to stop"
else
	code=1
	for name in tailscaled shelf; do
		[ $name = shelf ] && pid=$shelf_pid || pid=$tailscaled_pid
		alive "$pid" && continue
		wait "$pid"
		log "$name ended with code $?; stopping the container"
	done
fi

kill -TERM "$setup_pid" "$shelf_pid" "$tailscaled_pid" 2>/dev/null
waited=0
while alive "$shelf_pid" || alive "$tailscaled_pid"; do
	if [ "$waited" -ge "$stop_within" ]; then
		log "still running after $stop_within s; killing"
		kill -KILL "$shelf_pid" "$tailscaled_pid" 2>/dev/null
		code=1
		break
	fi
	sleep 1 &
	wait $!
	waited=$((waited + 1))
done
exit $code
