#!/usr/bin/env bash
# check-image.sh builds the production image (deploy/Dockerfile) and checks it
# as Unraid runs it: with the template's own Extra Parameters, the sample config
# (deploy/unraid) and a /config prepared as docs/install.md says. No stand-in is
# involved. It checks:
#   - the template and the sample config (E01-REQ-36, E01-REQ-39);
#   - the image's size (E01-REQ-37), and that no stand-in is in its files, its
#     config or its Shelf binary (E01-REQ-54, S5);
#   - the Go that built Shelf is the one in pins.txt (INV-15): a base image's
#     digest wins over its tag, so the tag alone proves nothing;
#   - tailscaled and Shelf run without root or any capability (E01-REQ-33), and
#     the first start logs a sign-in link (E01-REQ-35);
#   - no connection reaches Shelf from another container, or on 127.0.0.1, where
#     tailscaled forwards tailnet connections (E01-REQ-36, S1);
#   - Shelf's user cannot change shelf.toml, Shelf logs no config warning about
#     it, and /config holds only its three
#     entries after a restart (E01-REQ-55, E2);
#   - Shelf's memory (E01-REQ-38);
#   - the container ends when either process does, on a refused config, and
#     cleanly on `docker stop` (E01-REQ-34, INV-11);
#   - Shelf refuses a folder mounted from the directory above /config's source,
#     or from tailscale/ in it (I1). Only this script has real mounts;
#   - deploy/init.sh under the image's own shell (check-init.sh).
# What happens after the sign-in needs a tailnet: check-init.sh covers it with
# stubs, and docs/install.md lists what the author checks on the server.
#
# Usage: deploy/ci/check-image.sh [IMAGE]
# With IMAGE, the image stays under that name if every check passes, for
# publish-image.sh to push. Otherwise it is removed.
# Needs Docker, Go, python3 and a network: the first start asks Tailscale's
# servers for a sign-in link, which nobody opens. Prints ok or FAIL per check,
# and exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
max_image=150000000 # bytes, unpacked
max_memory=100000   # kB
image=${1:-shelf-image-check:ci}
keep=${1:+yes}
name=shelf-image-check # the container, its network and the prefix of its volumes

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
finish() {
	if [[ $fails -ne 0 ]]; then
		printf '%d check(s) FAILED\n' "$fails"
		exit 1
	fi
	echo "all image checks ok"
	exit 0
}

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-image.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
have_docker=
clean_docker() {
	docker rm --force "$name" >/dev/null 2>&1
	docker volume rm --force "$name-config" "$name-empty" "$name-media" >/dev/null 2>&1
	docker network rm "$name" >/dev/null 2>&1
}
# shellcheck disable=SC2317 # the trap calls it
cleanup() {
	if [[ -n $have_docker ]]; then
		clean_docker
		[[ -n $keep && $fails -eq 0 ]] || docker image rm --force "$image" >/dev/null 2>&1
	fi
	rm -rf "$work"
}
trap cleanup EXIT

# want WHAT GOT WANT
want() {
	if [[ $2 == "$3" ]]; then ok "$1: ${2:-none}"; else fail "$1: got '$2', want '$3'"; fi
}

# --- Without Docker: the template, the sample config and the Dockerfile ------

check_template() {
	local out line
	if ! out=$(python3 -I - "$repo/deploy/unraid/shelf.xml" "$repo/deploy/unraid/shelf.toml" 2>&1 <<-'PY'
		import sys, tomllib
		import xml.etree.ElementTree as ET
		t = ET.parse(sys.argv[1]).getroot()
		with open(sys.argv[2], "rb") as f:
		    c = tomllib.load(f)
		def want(what, got, expected):
		    print("ok  " if got == expected else "FAIL", f"{what}: {got}")
		configs = t.findall("Config")
		want("template: network", t.findtext("Network"), "bridge")
		want("template: privileged", t.findtext("Privileged"), "false")
		want("template: Unraid's own Tailscale", t.findtext("TailscaleEnabled"), "false")
		want("template: kinds of setting, so no port and no variable", sorted({x.get("Type") for x in configs}), ["Path"])
		extra = t.findtext("ExtraParams").split()
		want("template: extra parameters", extra, ["--hostname=shelf", "--cap-drop=ALL", "--security-opt=no-new-privileges:true"])
		modify = {r["folder"] for r in c["rules"] if r["access"] == "modify"}
		mounts = {f["path"]: "rw" if f["name"] in modify else "ro" for f in c["folder"]}
		want("template: mounts, as the sample config needs them", {x.get("Target"): x.get("Mode") for x in configs}, {"/config": "rw", **mounts})
		want("sample config: the media folder is read-only", mounts, {"/data/media": "ro"})
		want("sample config: trusted_proxies", c["trusted_proxies"], ["127.0.0.1"])
	PY
	); then
		fail "cannot check the template: $out"
		return
	fi
	while IFS= read -r line; do
		if [[ $line == 'ok '* ]]; then ok "${line#ok   }"; else fail "${line#FAIL }"; fi
	done <<<"$out"
	mapfile -t extra < <(sed -nE 's|.*<ExtraParams>(.*)</ExtraParams>.*|\1|p' "$repo/deploy/unraid/shelf.xml" | tr ' ' '\n')
}

check_dockerfile() {
	local out
	# Unraid's Docker may have no BuildKit.
	if out=$(grep -nE '^#[[:space:]]*syntax=|^(RUN|COPY|ADD) .*--(mount|chmod|link|checksum|network|security|exclude|parents)|<<' "$repo/deploy/Dockerfile"); then
		fail "the Dockerfile has BuildKit-only syntax: $out"
	else
		ok "the Dockerfile has no BuildKit-only syntax"
	fi
	if out=$(grep -E '^FROM ' "$repo/deploy/Dockerfile" | grep -vE '@sha256:[0-9a-f]{64}( |$)'); then
		fail "a base image is not pinned by digest: $out"
	else
		ok "every base image is pinned by digest"
	fi
}

# --- With Docker -------------------------------------------------------------

in_shelf() { docker exec "$name" "$@"; }
logs() { docker logs "$name" 2>&1; }
# Not a pipe: grep -q would end it early, and pipefail then reports a failure.
logged() { grep -qE -- "$1" <<<"$(logs)"; }

# within SECONDS COMMAND...: whether COMMAND succeeds in that time.
within() {
	local end=$((SECONDS + $1))
	shift
	until "$@"; do
		[[ $SECONDS -lt $end ]] || return 1
		sleep 1
	done
}

# prepare VOLUME [MODE [DIR]]: /config as the install notes make it, with the
# sample config at MODE, or without one. It is the volume, or DIR in it, such as
# /shelf.
prepare() {
	docker volume rm --force "$1" >/dev/null 2>&1
	docker run --rm --interactive --user 0:0 --volume "$1:/config" --entrypoint sh "$image" -c '
		set -e
		dir=/config$2
		mkdir -p "$dir/state" "$dir/tailscale"
		chown root:root "$dir" && chmod 0755 "$dir"
		chown 99:100 "$dir/state" "$dir/tailscale" && chmod 0700 "$dir/state" "$dir/tailscale"
		[ -z "$1" ] || { cat >"$dir/shelf.toml"; chown root:root "$dir/shelf.toml"; chmod "$1" "$dir/shelf.toml"; }
	' sh "${2-}" "${3-}" <"$repo/deploy/unraid/shelf.toml"
}

run_args() { # CONFIG [MEDIA]: volumes, or directories on Docker's host
	printf '%s\n' --network "$name" "${extra[@]}" --volume "$1:/config" --volume "${2:-$name-media}:/data/media:ro"
}

start() {
	local -a args
	mapfile -t args < <(run_args "$name-config")
	docker rm --force "$name" >/dev/null 2>&1
	if ! docker run --detach --name "$name" "${args[@]}" "$image" >/dev/null || ! within 30 logged '"msg":"shelf ready"'; then
		fail "the container did not start: $(logs | tail -n 25)"
		return 1
	fi
}

# want_refused WHERE COMMAND...: a wget that must get "connection refused".
want_refused() {
	local where=$1 out
	shift
	if out=$("$@" 2>&1); then
		fail "$where, forged login: it connected: $out"
	elif [[ $out == *"Connection refused"* ]]; then
		ok "$where, forged login: connection refused"
	else
		fail "$where, forged login: want connection refused, got: $out"
	fi
}

# want_audit WHEN N: audit lines so far, in the file and on stdout.
want_audit() {
	want "$1: audit lines in the file" "$(in_shelf cat /config/state/audit/audit.jsonl | grep -c .)" "$2"
	want "$1: audit lines on stdout" "$(logs | grep -cF '"msg":"audit"')" "$2"
}

# Prints NAME UID... GID CAPABILITIES NO_NEW_PRIVS for each process.
# shellcheck disable=SC2016 # the container's shell expands it
processes='for p in /proc/[0-9]*; do
	awk "/^Name:/ { n = \$2 } /^Uid:/ { u = \$2 \" \" \$3 \" \" \$4 \" \" \$5 } /^Gid:/ { g = \$2 }
		/^Cap(Prm|Eff|Bnd):/ { c = c \" \" \$2 } /^NoNewPrivs:/ { print n, u, g c, \$2 }" $p/status 2>/dev/null
done; true'

check_running() {
	local out who user port none='0000000000000000'
	out=$(in_shelf sh -c "$processes")
	for who in init.sh tailscaled shelf; do
		want "$who: uid (four), gid, capabilities (three), no_new_privs" "$(grep "^$who " <<<"$out" | sort -u)" \
			"$who 99 99 99 99 100 $none $none $none 1"
	done
	want "processes with another uid" "$(awk '$2 != 99' <<<"$out")" ''
	# shellcheck disable=SC2016 # the container's shell expands it
	out=$(in_shelf sh -c 'tr "\0" " " <"/proc/$(pidof tailscaled)/cmdline"')
	if [[ $out == *' --tun=userspace-networking '* ]]; then ok "tailscaled is in userspace mode"; else fail "tailscaled is not in userspace mode: $out"; fi

	out=$(docker inspect --format '{{.HostConfig.Privileged}} {{json .HostConfig.CapDrop}} {{json .HostConfig.SecurityOpt}} {{len .HostConfig.PortBindings}}' "$name")
	want "docker inspect: privileged, dropped, security options, published ports" "$out" 'false ["ALL"] ["no-new-privileges:true"] 0'
	out=$(docker inspect --format '{{range .Mounts}}{{.Destination}} {{.RW}}{{"\n"}}{{end}}' "$name" | grep . | LC_ALL=C sort | tr '\n' ';')
	want "docker inspect: mounts, and whether writable" "$out" '/config true;/data/media false;'

	if within 90 logged 'https://login\.tailscale\.com/a/'; then
		ok "the log shows the sign-in link"
	else
		fail "no sign-in link in the log: $(logs | grep -v '"msg":' | tail -n 25)"
	fi
	if in_shelf pidof shelf >/dev/null && in_shelf pidof tailscaled >/dev/null; then
		ok "Shelf and tailscaled keep running while signed out"
	else
		fail "Shelf or tailscaled stopped while signed out: $(logs | tail -n 25)"
	fi

	# S1. The login is one that the config lists, so only the refusal stops it.
	user=$(awk -F'"' '$1 ~ /^admins/ { print $2 }' "$repo/deploy/unraid/shelf.toml")
	local -a get=(wget -T 5 -O - --header "Tailscale-User-Login: $user")
	local -a other=(docker run --rm --network "$name" --entrypoint wget "$image" "${get[@]:1}")
	for port in 8080 8443; do
		want_refused "inside the container, 127.0.0.1:$port" in_shelf "${get[@]}" "http://127.0.0.1:$port/"
		want_refused "another container, port $port" "${other[@]}" "http://$name:$port/"
	done
	want_audit "after the refused connections" 0
	# The controls: Shelf does listen, and audits. From 127.0.0.2's own
	# container the request comes from 127.0.0.1, as Serve's do.
	out=$(in_shelf "${get[@]}" http://127.0.0.2:8080/ 2>&1)
	want "as Serve would connect, the folders for $user" "$(grep -oE '"/browse/[^"]*"' <<<"$out")" '"/browse/media"'
	out=$(in_shelf "${get[@]}" http://127.0.0.2:8443/ 2>&1)
	if [[ $out == *'404 Not Found'* ]]; then ok "as Serve would connect, the files listener: 404"; else fail "the files listener: want 404, got: $out"; fi
	want_audit "after one sign-in" 1
	if out=$(logs | grep -F '"level":"ERROR"'); then fail "Shelf logged an error: $out"; else ok "Shelf logs no error"; fi
	if out=$(logs | grep -F '"msg":"config warning"'); then fail "Shelf warns about a /config made as the install notes say: $out"; else ok "Shelf logs no config warning"; fi

	sleep 10
	# The most it has used so far, so at least what it uses idle.
	# shellcheck disable=SC2016 # the container's shell expands it
	out=$(in_shelf sh -c 'awk "/^VmHWM:/ { print \$2 }" "/proc/$(pidof shelf)/status"')
	if [[ $out =~ ^[0-9]+$ && $out -le $max_memory ]]; then
		ok "Shelf's memory: $out kB at most, limit $max_memory"
	else
		fail "Shelf's memory: '$out' kB, limit $max_memory"
	fi
}

check_config_dir() {
	local before after try
	before=$(in_shelf sha256sum /config/shelf.toml)
	while IFS= read -r try; do
		if in_shelf sh -c "$try" >/dev/null 2>&1; then
			fail "Shelf's user could: $try"
		else
			ok "Shelf's user cannot: $try"
		fi
	done <<-'TRIES'
		echo x >>/config/shelf.toml
		chmod 0666 /config/shelf.toml
		mv /config/shelf.toml /config/moved.toml
		rm -f /config/shelf.toml
		mv /etc/hostname /config/shelf.toml </dev/null
		cp /etc/hostname /config/new
		mv /config/state /config/moved
		chmod 0777 /config
	TRIES
	after=$(in_shelf sha256sum /config/shelf.toml)
	want "shelf.toml after that" "$after" "${before:-a checksum}"
	want "shelf.toml: owner, group, mode" "$(in_shelf stat -c '%u %g %a' /config/shelf.toml)" '0 0 644'

	if ! docker restart "$name" >/dev/null || ! within 30 in_shelf test -s /config/tailscale/tailscaled.state; then
		fail "after a restart, Tailscale's state is not in /config/tailscale: $(logs | tail -n 25)"
	else
		ok "after a restart, Tailscale's state is in /config/tailscale"
	fi
	want "/config after a restart" "$(in_shelf ls -A /config | tr '\n' ' ')" 'shelf.toml state tailscale '
}

# want_exit WHAT LOG_PATTERN: the container ends with code 1 and logs why.
want_exit() {
	local code
	code=$(timeout 30 docker wait "$name")
	want "$1: the container's exit code" "$code" 1
	if logged "$2"; then ok "$1: the log says so"; else fail "$1: no '$2' in the log: $(logs | tail -n 25)"; fi
}

# want_config_refused WHAT WANT_LOG CONFIG [MEDIA]: Shelf refuses the config, so
# the container ends. CONFIG and MEDIA are as for run_args.
want_config_refused() {
	local what=$1 want_log=$2 out code
	local -a args
	shift 2
	mapfile -t args < <(run_args "$@")
	out=$(timeout 60 docker run --rm "${args[@]}" "$image" 2>&1)
	code=$?
	if [[ $code -eq 1 ]] && grep -F '"msg":"config refused"' <<<"$out" | grep -qF "$want_log"; then
		ok "$what: the container ends, and the log names the problem"
	else
		fail "$what: exit code $code, want 1 and '$want_log': $out"
	fi
}

check_ends() {
	local victim began mode want_log
	for victim in tailscaled shelf; do
		start || continue
		# shellcheck disable=SC2016 # the container's shell expands it
		in_shelf sh -c 'kill -9 "$(pidof "$0")"' "$victim"
		want_exit "kill -9 $victim" "^init: $victim ended with code 137"
	done

	if start; then
		began=$SECONDS
		docker stop -t 10 "$name" >/dev/null
		want "docker stop: exit code" "$(docker inspect --format '{{.State.ExitCode}}' "$name")" 0
		if [[ $((SECONDS - began)) -lt 10 ]]; then ok "docker stop: within 10 s"; else fail "docker stop took $((SECONDS - began)) s"; fi
		if logged '"msg":"shelf stopping"' && logged 'tailscaled got signal terminated'; then
			ok "docker stop: both stopped cleanly"
		else
			fail "docker stop: one did not stop cleanly: $(logs | tail -n 25)"
		fi
	fi

	for mode in '' 0666; do
		want_log='cannot open the config file'
		[[ -z $mode ]] || want_log='writable by its group or by everyone'
		if ! prepare "$name-empty" "$mode"; then
			fail "cannot prepare /config"
			continue
		fi
		want_config_refused "shelf.toml ${mode:-missing}" "$want_log" "$name-empty"
	done
}

# The volume plays the part of appdata: /config is shelf/ in it.
check_exposing_mounts() {
	local appdata want_log="must not contain, be or sit inside the config file's directory"
	if ! prepare "$name-empty" 0644 /shelf ||
		! appdata=$(docker volume inspect --format '{{.Mountpoint}}' "$name-empty") || [[ -z $appdata ]]; then
		fail "cannot prepare /config in a directory of its own"
		return
	fi
	want_config_refused "a folder mounted from above /config" "$want_log" "$appdata/shelf" "$appdata"
	want_config_refused "a folder mounted from /config's tailscale/" "$want_log" "$appdata/shelf" "$appdata/shelf/tailscale"
}

extra=()
check_template
check_dockerfile
if ! docker version >/dev/null 2>&1; then
	fail "Docker is not available, so the image is not checked"
	finish
fi
have_docker=1
clean_docker # what an earlier run may have left

if ! revision=$(git -C "$repo" rev-parse HEAD); then
	fail "cannot tell which commit this is"
	finish
fi
if ! docker build --file "$repo/deploy/Dockerfile" --tag "$image" \
	--label "org.opencontainers.image.source=https://github.com/${GITHUB_REPOSITORY:-zttimmerman/shelf}" \
	--label "org.opencontainers.image.revision=$revision" "$repo" 2>&1 | tee "$work/build.log"; then
	fail "the image does not build:"$'\n'"$(tail -n 25 "$work/build.log")"
	finish
fi
if ! docker network create "$name" >/dev/null || ! docker volume create "$name-media" >/dev/null || ! prepare "$name-config" 0644; then
	fail "cannot prepare the network and volumes"
	finish
fi

if start; then
	size=$(docker export "$name" | wc -c)
	if [[ $size -gt 0 && $size -le $max_image ]]; then
		ok "image size: $size bytes unpacked, limit $max_image"
	else
		fail "image size: $size bytes unpacked, limit $max_image"
	fi
	if docker cp "$name:/shelf" "$work/shelf"; then
		"$repo/deploy/ci/check-release-exclusion.sh" "$work/shelf" 2>&1 | tee "$work/out" ||
			fail "check-release-exclusion.sh fails on the image's Shelf binary:"$'\n'"$(grep '^FAIL' "$work/out")"
		built=$(go version "$work/shelf" 2>&1)
		want "the Go that built Shelf" "${built#"$work/shelf: "}" "go$(sed -n 's/^go //p' "$repo/deploy/ci/pins.txt")"
	else
		fail "cannot copy the Shelf binary out of the image"
	fi
	check_running
	check_config_dir
fi
for mode in --image --image-self-test; do
	"$repo/deploy/ci/check-release-exclusion.sh" "$mode" "$image" 2>&1 | tee "$work/out" ||
		fail "check-release-exclusion.sh $mode fails:"$'\n'"$(grep '^FAIL' "$work/out")"
done
check_ends
check_exposing_mounts
# --init, because the script's own shell is not made to be PID 1.
docker run --rm --init --volume "$repo/deploy:/src/deploy:ro" --entrypoint sh "$image" /src/deploy/ci/check-init.sh 2>&1 | tee "$work/out" ||
	fail "check-init.sh fails under the image's shell:"$'\n'"$(grep '^FAIL' "$work/out")"
finish
