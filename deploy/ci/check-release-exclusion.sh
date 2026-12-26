#!/usr/bin/env bash
# check-release-exclusion.sh proves that a release binary cannot link, hold or
# enable the development identity stand-in (deploy/dev/standin), which can claim
# any identity (E01-REQ-50, threat S5). The checks are those of the stand-in ADR
# (decision-record-dev-identity-stand-in):
#   X-0  no go.work anywhere in the checkout, tracked or not
#   X-1  `go list -deps ./cmd/shelf`, as the release builds it, has no stand-in
#        package
#   X-2  build info: no stand-in module, and the release settings, from
#        check-release-build.sh --settings. Go hides -ldflags under -trimpath,
#        so extra ones such as -X pass here; only the rebuild in the full
#        check-release-build.sh catches them, and CI's release job runs that on
#        the same binary
#   X-4  the binary's bytes hold no stand-in marker, module path or setting name
#   X-5  the binary's flags are exactly the list below
#   X-6  the binary refuses each stand-in config key, names it, and opens no
#        port
#   X-8  no file in the production image has a path with "standin" or
#        "deploy/dev", or holds one of the X-4 strings
#   X-9  the production image's config (entrypoint, command, environment,
#        ports, labels and the rest) names no stand-in
# X-3 (symbols) is left out: release binaries are stripped. X-7 is a Go test in
# internal/config.
#
# X-0 and X-1 read this checkout, X-8 and X-9 an image, and the others the
# binary. Give it the binary from build-release.sh, never a test build. It is a
# shell script because a Go test cannot run a binary (INV-02).
#
# Usage:
#   deploy/ci/check-release-exclusion.sh <binary>
#   deploy/ci/check-release-exclusion.sh --self-test
#   deploy/ci/check-release-exclusion.sh --image <image>            X-8 and X-9
#   deploy/ci/check-release-exclusion.sh --image-self-test <image>
# The last two need Docker; check-image.sh runs them, and the first form on the
# binary copied out of the image.
#
# Prints ok or FAIL per check. A check that cannot run prints FAIL. Every check
# runs, then any FAIL makes the script exit non-zero. --self-test is X-10: the
# script must pass a clean build and fail each deliberately wrong one, naming
# what is wrong. --image-self-test does the same for X-8 and X-9, with wrong
# images made from the given one.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)

standin_dir=deploy/dev/standin
standin_module=github.com/zttimmerman/shelf/deploy/dev/standin
marker=SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
setting_prefix=STANDIN_

# The release binary's flags. A new flag is added here in a reviewed change.
want_flags='config'

fails=0
ok()   { printf 'ok   %s\n' "$*"; }
# One line per check: a multi-line message is joined.
fail() {
	local msg=$*
	printf 'FAIL %s\n' "${msg//$'\n'/ | }"
	fails=$((fails + 1))
}

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-exclusion.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
control_pid=
stop_control() {
	[[ -n $control_pid ]] || return 0
	kill "$control_pid" 2>/dev/null
	wait "$control_pid" 2>/dev/null
	control_pid=
}
trap 'stop_control; rm -rf "$work"' EXIT

x0_workspace() {
	local found
	if ! found=$(find "$repo" -path "$repo/.git" -prune -o -name go.work -print 2>&1); then
		fail "X-0 cannot search the checkout for go.work: $found"
	elif [[ -n $found ]]; then
		fail "X-0 a go.work file exists in the checkout: $found"
	else
		ok "X-0 no go.work in the checkout"
	fi
}

x1_build_graph() {
	local deps bad
	# The environment and flags of build-release.sh.
	if ! deps=$(cd "$repo" && env -u GOEXPERIMENT -u GOFIPS140 -u GODEBUG -u GOAMD64 \
		GOENV=off GOTOOLCHAIN=local GOFLAGS= GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go list -deps -trimpath -ldflags='-s -w' ./cmd/shelf 2>&1); then
		fail "X-1 go list -deps ./cmd/shelf failed: $deps"
	elif ! grep -qx 'github.com/zttimmerman/shelf/cmd/shelf' <<<"$deps"; then
		fail "X-1 go list -deps does not list cmd/shelf itself: $deps"
	elif bad=$(grep -iF standin <<<"$deps"); then
		fail "X-1 the build graph of cmd/shelf holds the stand-in: $bad"
	else
		ok "X-1 none of the $(wc -l <<<"$deps") packages in cmd/shelf's build graph is the stand-in"
	fi
}

x2_build_info() {
	local bin=$1 info bad out code line
	if ! info=$(go version -m "$bin" 2>&1); then
		fail "X-2 go version -m failed: $info"
	elif [[ $info != *$'\tpath\tgithub.com/zttimmerman/shelf/cmd/shelf'* ]]; then
		fail "X-2 the build info is not that of cmd/shelf: $info"
	elif bad=$(tail -n +2 <<<"$info" | grep -iF standin); then
		# The first line holds only the binary's path.
		fail "X-2 the build info names the stand-in: $bad"
	else
		ok "X-2 the build info names no stand-in module"
	fi

	out=$("$repo/deploy/ci/check-release-build.sh" --settings "$bin" 2>&1)
	code=$?
	while IFS= read -r line; do
		case $line in
		'ok '*) ok "X-2 ${line#ok   }" ;;
		'FAIL '*) fail "X-2 ${line#FAIL }" ;;
		esac
	done <<<"$out"
	if [[ $code -ne 0 ]] && ! grep -q '^FAIL ' <<<"$out"; then
		fail "X-2 check-release-build.sh --settings exited $code: $out"
	elif ! grep -qE '^(ok|FAIL) ' <<<"$out"; then
		fail "X-2 check-release-build.sh --settings checked nothing: $out"
	fi
}

x4_strings() {
	local bin=$1 text code
	for text in "$marker" "$standin_module" "$setting_prefix"; do
		# A string the stand-in no longer holds would make the check empty.
		if ! grep -rqF -- "$text" "$repo/$standin_dir"; then
			fail "X-4 $text is not in $standin_dir, so looking for it proves nothing"
			continue
		fi
		grep -qaF -- "$text" "$bin" 2>/dev/null
		code=$?
		case $code in
		0) fail "X-4 the binary contains $text" ;;
		1) ok "X-4 the binary does not contain $text" ;;
		*) fail "X-4 cannot read the binary to look for $text (grep exit $code)" ;;
		esac
	done
}

x5_flags() {
	local bin=$1 out code flags
	out=$(timeout 10 "$bin" -h 2>&1)
	code=$?
	flags=$(sed -nE 's/^  -([^[:space:]]+).*/\1/p' <<<"$out" | LC_ALL=C sort)
	if [[ $code -ne 0 ]]; then
		fail "X-5 the binary with -h exited $code: $out"
	elif [[ $flags != "$want_flags" ]]; then
		fail "X-5 the flags are not exactly the listed '$want_flags': ${flags:-none}"
	elif grep -qiE 'standin|dev' <<<"$flags"; then
		fail "X-5 a flag looks like a development switch: $flags"
	else
		ok "X-5 the only flag is -$want_flags"
	fi
}

# x6_config writes the sample config from docs/config.md, with a folder that
# exists and the given listener ports.
x6_config() {
	local app=$1 files=$2
	printf 'app_listen_port = %d\nfiles_listen_port = %d\n' "$app" "$files"
	awk '/^```toml$/ { on = 1; next } /^```$/ && on { exit } on' "$repo/docs/config.md" |
		sed "s|/data/media|$work/x6/media|"
}

x6_config_refused() {
	local bin=$1 dir=$work/x6 app files i j key name out code
	mkdir -p "$dir/media" "$dir/config"

	# The control: the same config without the extra key starts. It keeps both
	# ports, so a refused run that tried to listen would log "cannot listen".
	for ((i = 0; i < 5; i++)); do
		app=$((20000 + RANDOM % 10000)) files=$((app + 1))
		x6_config "$app" "$files" >"$dir/config/control.toml"
		chmod 0644 "$dir/config/control.toml"
		"$bin" -config "$dir/config/control.toml" >"$dir/control.log" 2>&1 &
		control_pid=$!
		for ((j = 0; j < 100; j++)); do
			grep -q '"msg":"shelf ready"' "$dir/control.log" && break 2
			kill -0 "$control_pid" 2>/dev/null || break
			sleep 0.1
		done
		stop_control
		grep -q '"msg":"cannot listen"' "$dir/control.log" || break # else other ports
	done
	if [[ -z $control_pid ]]; then
		fail "X-6 the binary does not start with the sample config, so refusals prove nothing: $(cat "$dir/control.log")"
	else
		ok "X-6 the binary starts with the sample config"
	fi

	for name in 'dev_identity = true' '[standin] login' 'standin_login'; do
		case $name in
		dev_identity*) key=dev_identity ;;
		'[standin]'*) key=standin ;;
		*) key=standin_login ;;
		esac
		{
			[[ $key == dev_identity ]] && echo 'dev_identity = true'
			[[ $key == standin_login ]] && echo 'standin_login = "alice@example.com"'
			x6_config "$app" "$files"
			[[ $key == standin ]] && printf '\n[standin]\nlogin = "alice@example.com"\n'
		} >"$dir/config/refused.toml"
		chmod 0644 "$dir/config/refused.toml"
		out=$(timeout 10 "$bin" -config "$dir/config/refused.toml" 2>&1)
		code=$?
		if [[ $code -ne 1 ]]; then
			fail "X-6 $name: exit code $code, want 1 (124 means it kept running): $out"
		elif ! grep '"msg":"config refused"' <<<"$out" | grep -qF "\"key\":\"$key\""; then
			fail "X-6 $name: no log line refuses the key $key: $out"
		elif grep -qE '"msg":"(shelf ready|cannot listen)"' <<<"$out"; then
			fail "X-6 $name: the binary tried to open a port: $out"
		else
			ok "X-6 $name: refused, naming $key, with no port opened"
		fi
	done
	stop_control
}

check() {
	local bin=$1
	[[ $bin == /* ]] || bin=$PWD/$bin
	x0_workspace
	x1_build_graph
	x2_build_info "$bin"
	x4_strings "$bin"
	x5_flags "$bin"
	x6_config_refused "$bin"
	if [[ $fails -ne 0 ]]; then
		printf '%d check(s) FAILED for %s\n' "$fails" "$1"
		return 1
	fi
}

# x8_files IMAGE: export the image's whole filesystem as one tar and search it.
x8_files() {
	local image=$1 tar=$work/image.tar cid out paths bad text code
	if ! cid=$(docker create "$image" 2>"$work/err"); then
		fail "X-8 cannot make a container from $image: $(cat "$work/err")"
		return
	fi
	out=$(docker export --output "$tar" "$cid" 2>&1)
	code=$?
	docker rm "$cid" >/dev/null 2>&1
	if [[ $code -ne 0 ]]; then
		fail "X-8 cannot export $image: $out"
		return
	fi
	if ! paths=$(tar -tf "$tar" 2>&1); then
		fail "X-8 cannot list the files of $image: $paths"
		return
	fi
	if ! grep -qx 'shelf' <<<"$paths"; then
		fail "X-8 $image does not hold /shelf, so its files prove nothing"
	elif bad=$(grep -iE 'standin|deploy/dev' <<<"$paths"); then
		fail "X-8 the image has a stand-in path: $bad"
	else
		ok "X-8 none of the image's $(wc -l <<<"$paths") paths is the stand-in's"
	fi

	# The tar holds each file's bytes unchanged, so one search covers them all.
	for text in "$marker" "$standin_module" "$setting_prefix"; do
		if ! grep -rqF -- "$text" "$repo/$standin_dir"; then
			fail "X-8 $text is not in $standin_dir, so looking for it proves nothing"
			continue
		fi
		grep -qaF -- "$text" "$tar"
		code=$?
		case $code in
		0)
			# shellcheck disable=SC2016 # the shell that tar starts expands these
			bad=$(X8_TEXT=$text tar -xf "$tar" --to-command='if grep -qaF -- "$X8_TEXT"; then echo "$TAR_FILENAME"; else cat >/dev/null; fi' 2>/dev/null)
			fail "X-8 the image contains $text, in: ${bad:-a path or link}"
			;;
		1) ok "X-8 no file in the image contains $text" ;;
		*) fail "X-8 cannot read the exported image to look for $text (grep exit $code)" ;;
		esac
	done
	rm -f "$tar"
}

# x9_config IMAGE: search the image's whole config, not only the five fields
# the ADR names.
x9_config() {
	local image=$1 config bad
	if ! config=$(docker image inspect --format '{{json .Config}}' "$image" 2>&1); then
		fail "X-9 cannot inspect $image: $config"
	elif [[ $config != *'"Entrypoint":['* ]]; then
		fail "X-9 the config of $image has no entrypoint, so it proves nothing: $config"
	elif bad=$(tr ',' '\n' <<<"$config" | grep -iE 'standin|stand-in|deploy/dev'); then
		fail "X-9 the image's config names the stand-in: $bad"
	else
		ok "X-9 the image's config names no stand-in"
	fi
}

check_image() {
	x8_files "$1"
	x9_config "$1"
	if [[ $fails -ne 0 ]]; then
		printf '%d check(s) FAILED for %s\n' "$fails" "$1"
		return 1
	fi
}

# expect_image NAME IMAGE CHECK TEXT: this script must fail on IMAGE, in CHECK
# only, and with TEXT, an extended regular expression, on a FAIL line. With
# CHECK "all", X-8 and X-9 must both fail.
expect_image() {
	local name=$1 image=$2 id=$3 text=$4 out code failed
	out=$("$repo/deploy/ci/check-release-exclusion.sh" --image "$image" 2>&1)
	code=$?
	failed=$(sed -nE 's/^FAIL (X-[0-9]+) .*/\1/p' <<<"$out" | sort -u | tr '\n' ' ')
	[[ $id != all ]] || id='X-8 X-9'
	if [[ $code -ne 0 && $failed == "$id " ]] && grep '^FAIL ' <<<"$out" | grep -qE -- "$text"; then
		ok "X-10 $name: $id fails, naming what is wrong ($text)"
	else
		fail "X-10 $name: want only $id to fail, with '$text': exit $code: $out"
	fi
}

image_self_test() {
	local base=$1 name id text instruction tag i=0 built=()
	mkdir -p "$work/ctx"
	printf 'x\n' >"$work/ctx/plain"
	printf 'a %s b\n' "$marker" >"$work/ctx/marker"
	while IFS='|' read -r name id text instruction; do
		i=$((i + 1)) tag=shelf-exclusion-self-test:$i
		if ! printf 'FROM %s\n%s\n' "$base" "$instruction" >"$work/ctx/Dockerfile" ||
			! docker build --quiet --tag "$tag" "$work/ctx" >"$work/err" 2>&1; then
			fail "X-10 $name: cannot build the wrong image: $(cat "$work/err")"
			continue
		fi
		built+=("$tag")
		expect_image "$name" "$tag" "$id" "$text"
	done <<-'CASES'
		a file under deploy/dev|X-8|srv/deploy/dev/plain|COPY plain /srv/deploy/dev/plain
		a file named standin|X-8|usr/local/bin/standin|COPY plain /usr/local/bin/standin
		a file with the marker|X-8|NOT-FOR-PRODUCTION, in: .*etc/harmless|COPY marker /etc/harmless
		a STANDIN_LOGIN environment entry|X-9|STANDIN_LOGIN|ENV STANDIN_LOGIN=alice@example.com
		a stand-in label|X-9|standin|LABEL role=standin
		a stand-in entrypoint|X-9|standin|ENTRYPOINT ["/standin"]
	CASES
	expect_image "a missing image" shelf-exclusion-self-test:none all 'cannot'
	[[ ${#built[@]} -eq 0 ]] || docker image rm --force "${built[@]}" >/dev/null 2>&1
	[[ $fails -eq 0 ]]
}

# --- X-10: self-test ---------------------------------------------------------

# copy_tree DIR: this checkout as a commit would hold it, without .git.
copy_tree() {
	local f
	mkdir -p "$1" || return 1
	git -C "$repo" ls-files -z --cached --others --exclude-standard >"$work/files" || return 1
	while IFS= read -r -d '' f; do
		# Skip a tracked file that is deleted here, without failing the pipeline.
		if [[ -e $repo/$f ]]; then printf '%s\0' "$f"; fi
	done <"$work/files" | tar -C "$repo" --null -T - -cf - | tar -C "$1" -xf -
}

# import_standin DIR: make cmd/shelf import the stand-in. Go refuses to import
# package main, so the copy's stand-in gets another package name first.
import_standin() {
	sed -i 's/^package main$/package standin/' "$1/$standin_dir"/*.go &&
		printf 'package main\n\nimport _ "%s"\n' "$standin_module" >"$1/cmd/shelf/extra.go"
}

# wrong_build DIR ENV... -- FLAG...: build DIR's cmd/shelf without
# build-release.sh.
wrong_build() {
	local dir=$1
	shift
	local -a envs=()
	while [[ $1 != -- ]]; do envs+=("$1"); shift; done
	shift
	(cd "$dir" && env -u GOEXPERIMENT -u GOFIPS140 -u GODEBUG -u GOAMD64 \
		GOENV=off GOTOOLCHAIN=local GOFLAGS= CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "${envs[@]}" \
		go build "$@" -o "$dir/bin/shelf" ./cmd/shelf)
}

# expect NAME DIR BINARY TEXT...: DIR's own copy of this script must fail on
# BINARY, with every check reporting, and with each TEXT on some FAIL line. A
# TEXT is an extended regular expression.
expect() {
	local name=$1 dir=$2 bin=$3 out code text id bad=0
	shift 3
	out=$("$dir/deploy/ci/check-release-exclusion.sh" "$bin" 2>&1)
	code=$?
	if [[ $code -eq 0 ]]; then
		fail "X-10 $name: the script passed it"
		return
	fi
	for id in X-0 X-1 X-2 X-4 X-5 X-6; do
		grep -qE "^(ok  |FAIL) $id " <<<"$out" || { fail "X-10 $name: $id did not report"; bad=1; }
	done
	for text in "$@"; do
		grep '^FAIL ' <<<"$out" | grep -qE -- "$text" || { fail "X-10 $name: no FAIL line matches '$text'"; bad=1; }
	done
	if [[ $bad -eq 0 ]]; then
		ok "X-10 $name: fails, naming what is wrong ($(printf '%s; ' "$@"))"
	else
		printf '%s\n' "$out" | sed 's/^/    /'
	fi
}

self_test() {
	local out d go_version
	local mod=${standin_module//./\\.}

	d=$work/clean
	if ! copy_tree "$d"; then
		fail "X-10 cannot copy the checkout"
		return 1
	fi
	if ! out=$("$d/deploy/ci/build-release.sh" 2>&1); then
		fail "X-10 clean copy: the release build failed: $out"
		return 1
	fi
	if out=$("$d/deploy/ci/check-release-exclusion.sh" "$d/bin/shelf" 2>&1); then
		ok "X-10 clean copy: passes"
	else
		fail "X-10 clean copy: does not pass: $out"
	fi

	# (a) The stand-in as a dependency, built with the release command.
	d=$work/a
	if cp -a "$work/clean" "$d" && import_standin "$d" &&
		printf '\nrequire %s v0.0.0\n\nreplace %s => ./%s\n' "$standin_module" "$standin_module" "$standin_dir" >>"$d/go.mod" &&
		"$d/deploy/ci/build-release.sh"; then
		expect "(a) require and replace" "$d" "$d/bin/shelf" "X-1 .*$mod" "X-2 .*dep.*$mod" "X-4 .*$mod"
	else
		fail "X-10 (a): cannot make the wrong build"
	fi

	# (b) A workspace. X-1 cannot run here (go list fails), and the checks
	# after it must still run.
	d=$work/b
	go_version=$(awk '$1 == "go" { print $2; exit }' "$work/clean/go.mod")
	if cp -a "$work/clean" "$d" && import_standin "$d" &&
		printf 'go %s\n\nuse (\n\t.\n\t./%s\n)\n' "$go_version" "$standin_dir" >"$d/go.work" &&
		wrong_build "$d" GOWORK="$d/go.work" -- -trimpath -ldflags='-s -w'; then
		expect "(b) go.work" "$d" "$d/bin/shelf" 'X-0 .*go\.work' "X-1 go list .*failed.*" "X-2 .*dep.*$mod" "X-4 .*$mod"
	else
		fail "X-10 (b): cannot make the wrong build"
	fi

	# (c) A build tag.
	d=$work/c
	if cp -a "$work/clean" "$d" && wrong_build "$d" GOWORK=off -- -trimpath -ldflags='-s -w' -tags devstandin; then
		expect "(c) -tags devstandin" "$d" "$d/bin/shelf" 'X-2 -tags=devstandin'
	else
		fail "X-10 (c): cannot make the wrong build"
	fi

	# (d) Without the release flags.
	d=$work/d
	if cp -a "$work/clean" "$d" && wrong_build "$d" GOWORK=off --; then
		expect "(d) no -trimpath, no -s -w" "$d" "$d/bin/shelf" 'X-2 -trimpath' 'X-2 -ldflags -s' 'X-2 -ldflags -w'
	else
		fail "X-10 (d): cannot make the wrong build"
	fi

	# Checks that cannot run report FAIL, and the rest still run.
	expect "missing binary" "$work/clean" "$work/none" 'X-2 go version -m failed' 'X-4 cannot read' 'X-5 ' 'X-6 .*does not start'

	# A program with a stand-in flag that accepts every config, to show that
	# X-5 and X-6 can fail.
	cat >"$work/accepts" <<-'SCRIPT'
		#!/bin/sh
		if [ "$1" = -h ]; then printf '  -config string\n  -standin\n'; exit 0; fi
		echo '{"msg":"shelf ready"}'
		grep -Eq 'standin|dev_identity' "$2" || exec sleep 60
	SCRIPT
	chmod +x "$work/accepts"
	expect "a binary that accepts the stand-in" "$work/clean" "$work/accepts" \
		'X-5 .*standin' 'X-6 dev_identity' 'X-6 \[standin\]' 'X-6 standin_login'

	[[ $fails -eq 0 ]]
}

case ${1:-} in
'') echo "usage: check-release-exclusion.sh <binary> | --self-test | --image <image> | --image-self-test <image>" >&2; exit 2 ;;
--self-test) self_test ;;
--image) check_image "${2:?--image needs an image}" ;;
--image-self-test) image_self_test "${2:?--image-self-test needs an image}" ;;
*) check "$1" ;;
esac
