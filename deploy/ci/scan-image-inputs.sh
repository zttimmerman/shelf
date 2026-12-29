#!/usr/bin/env bash
# scan-image-inputs.sh looks for known flaws in the three Go programs that the
# production image holds: Shelf, and the pinned tailscale and tailscaled
# (INV-15, T5). .github/workflows/scan.yml runs it every day. It is not a gate:
# a new flaw in Tailscale must not block a merge that has nothing to do with it.
#
# Usage: deploy/ci/scan-image-inputs.sh [--self-test]
# Needs Go, govulncheck, jq, curl and a network. Prints ok, FAIL, note or an
# accepted flaw per line, and exits non-zero on any FAIL. stdout is the report that
# report-scan.sh compares from day to day, so it holds nothing that differs
# between two runs with the same result; the details go to stderr.
# --self-test runs it against stubs, with no network.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)

# Flaws that the author has accepted, each for one Tailscale version: after an
# update these lines no longer count, and can go. A flaw in Shelf is never
# accepted here. While the pinned version has a line, a newer stable Tailscale is
# reported, because it may fix the flaw. A line whose flaw the scan does not find
# fails: it is stale, or the scan no longer sees flaws.
accepted=(
	# Accepted 2026-12-29. Fixed in Go 1.27.5; Tailscale 1.106.6 uses 1.27.4.
	'1.106.6 GO-2026-7037'
	'1.106.6 GO-2026-7038'
	'1.106.6 GO-2026-7039'
	'1.106.6 GO-2026-7049'
	'1.106.6 GO-2026-7051'
	'1.106.6 GO-2026-7052'
	# Accepted 2026-12-29. In github.com/pkg/sftp.
	'1.106.6 GO-2026-7077'
)

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-scan.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
trap 'rm -rf "$work"' EXIT

fails=0
ok()   { printf 'ok   %s\n' "$*"; }
# In GitHub Actions a failure is also an annotation, which can be read without
# access to the job's log.
fail() {
	printf 'FAIL %s\n' "$*"
	fails=$((fails + 1))
	[[ ${GITHUB_ACTIONS-} != true ]] || printf '::error::%s\n' "$*" >&2
}

# is_accepted ID: for the pinned Tailscale version.
is_accepted() {
	local line
	for line in "${accepted[@]}"; do [[ $line != "$version $1" ]] || return 0; done
	return 1
}

# What the scans of tailscale and tailscaled found: how many could be read, and
# each accepted flaw.
scanned=0
declare -A met=()

# scan NAME PROGRAM: NAME is shelf, tailscale or tailscaled. A flaw counts if
# the program holds one of its functions; one that only its modules have is a
# note. In a stripped program, as Shelf's is,
# govulncheck cannot tell, and counts every function of the module.
scan() {
	local name=$1 program=$2 found kind id summary before=$fails
	if ! govulncheck -mode=binary -format json "$program" >"$work/scan.json"; then
		fail "$name: govulncheck failed, or could not read its flaw database"
		return
	fi
	# In this format it exits 0 whatever it finds. The first check is that it
	# did scan a Go program, down to its functions.
	if ! jq -es '(map(.config // empty) | length == 1 and .[0].scan_mode == "binary" and .[0].scan_level == "symbol")
			and (map(.SBOM // empty) | length == 1 and (.[0].go_version | startswith("go")))' "$work/scan.json" >/dev/null ||
		! found=$(jq -rs '(map(.osv // empty) | map({(.id): (.summary // "no summary")}) | add // {}) as $about
			| map(.finding // empty) | group_by(.osv)[]
			| (if any(.[]; .trace[0].function) then "flaw" else "note" end) as $kind | .[0].osv
			| "\($kind) \(.) \($about[.] // "no summary" | gsub("\\s+"; " "))"' "$work/scan.json"); then
		fail "$name: cannot read govulncheck's answer"
		return
	fi
	[[ $name == shelf ]] || scanned=$((scanned + 1))
	while read -r kind id summary; do
		[[ -n $id ]] || continue
		if [[ $kind == note ]]; then
			printf 'note %s is in a module of %s, but not in the program: %s\n' "$id" "$name" "$summary"
		elif [[ $name != shelf ]] && is_accepted "$id"; then
			met[$id]=1
			printf 'accepted for Tailscale %s: %s in %s: %s\n' "$version" "$id" "$name" "$summary"
		else
			fail "$id in $name: $summary (https://pkg.go.dev/vuln/$id)"
		fi
	done <<<"$found"
	[[ $fails -ne $before ]] || ok "$name: no flaw that is not accepted"
}

scan_shelf() {
	if "$repo/deploy/ci/build-release.sh" "$work/shelf" >&2; then
		scan shelf "$work/shelf"
	else
		fail "shelf: the release build failed"
	fi
}

# The archive as deploy/Dockerfile gets it: check-lint-gates.sh holds the
# Dockerfile to the same pin.
scan_tailscale() {
	local pin sum address newest line name
	local re='^download ([0-9a-f]{64}) (https://pkgs\.tailscale\.com/stable/tailscale_([0-9]+\.[0-9]+\.[0-9]+)_amd64\.tgz)$'
	pin=$(grep '/tailscale_' "$repo/deploy/ci/pins.txt")
	if [[ ! $pin =~ $re ]]; then
		fail "pins.txt: want one download pin for Tailscale, got: ${pin:-none}"
		return
	fi
	sum=${BASH_REMATCH[1]} address=${BASH_REMATCH[2]} version=${BASH_REMATCH[3]}

	if ! curl -fsSL --retry 3 --max-time 300 -o "$work/tailscale.tgz" "$address"; then
		fail "cannot download $address"
	elif ! sha256sum -c - <<<"$sum  $work/tailscale.tgz" >&2; then
		fail "$address does not have the pinned checksum"
	elif ! tar -xzf "$work/tailscale.tgz" -C "$work" --strip-components=1 --no-same-owner \
		"tailscale_${version}_amd64/tailscale" "tailscale_${version}_amd64/tailscaled"; then
		fail "cannot unpack $address"
	else
		for name in tailscale tailscaled; do scan "$name" "$work/$name"; done
	fi

	if [[ $scanned -eq 2 ]]; then
		for line in "${accepted[@]}"; do
			[[ $line != "$version "* || -v met[${line#* }] ]] ||
				fail "${line#* } is accepted for Tailscale $version but was not found: the line is stale, or the scan no longer sees flaws"
		done
	fi

	for line in "${accepted[@]}"; do
		[[ $line == "$version "* ]] || continue
		if ! newest=$(curl -fsSL --retry 3 --max-time 60 'https://pkgs.tailscale.com/stable/?mode=json' | jq -r .TarballsVersion) ||
			[[ ! $newest =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
			fail "cannot tell the newest stable Tailscale"
		elif [[ $newest != "$version" && $(printf '%s\n' "$version" "$newest" | sort -V | tail -n 1) == "$newest" ]]; then
			fail "Tailscale $newest is out, and the pinned $version has accepted flaws: see whether an update fixes them"
		else
			ok "Tailscale $version is the newest stable version"
		fi
		break
	done
}

# --- Self-test ----------------------------------------------------------------

self_test() {
	local bad=0 t=$work/repo sum
	mkdir -p "$t/deploy/ci" "$work/bin" "$work/tar/tailscale_1.2.3_amd64"
	# This script with a known accepted list, in a repo of its own.
	if ! awk '/^accepted=\($/ { print "accepted=(\"1.2.2 GO-1-3\" \"1.2.3 GO-1-1\" \"1.2.3 GO-1-2\")"; skip = 1; n++ }
		!skip { print }
		skip && /^\)$/ { skip = 0 }
		END { exit !(n == 1 && !skip) }' "$repo/deploy/ci/scan-image-inputs.sh" >"$t/deploy/ci/scan-image-inputs.sh"; then
		echo "FAIL self-test: cannot replace the accepted list"
		return 1
	fi
	for name in tailscale tailscaled; do echo "$name" >"$work/tar/tailscale_1.2.3_amd64/$name"; done
	tar -czf "$work/archive.tgz" -C "$work/tar" tailscale_1.2.3_amd64
	sum=$(sha256sum "$work/archive.tgz" | cut -d' ' -f1)

	cat >"$t/deploy/ci/build-release.sh" <<-'STUB'
		#!/usr/bin/env bash
		[[ $FAIL_ON != build ]] && echo shelf >"$1"
	STUB
	cat >"$work/bin/curl" <<-'STUB'
		#!/usr/bin/env bash
		if [[ $* == *'?mode=json' ]]; then
			[[ $FAIL_ON != newest ]] && printf '{"TarballsVersion":"%s"}\n' "$NEWEST"
		else
			[[ $FAIL_ON != download && ${*: -1} == https://pkgs.tailscale.com/stable/tailscale_1.2.*_amd64.tgz ]] || exit 22
			while [[ $1 != -o ]]; do shift; done
			cp "$ARCHIVE" "$2"
		fi
	STUB
	# FLAWS holds PROGRAM:ID:FUNCTION, separated by spaces.
	cat >"$work/bin/govulncheck" <<-'STUB'
		#!/usr/bin/env bash
		[[ $1 == -mode=binary && $2 == -format && $3 == json ]] || exit 2
		program=$(<"$4")
		[[ $FAIL_ON != "scan $program" ]] || exit 1
		[[ $FAIL_ON != "empty $program" ]] || exit 0
		[[ $FAIL_ON != "garbled $program" ]] || { echo '{"config":'; exit 0; }
		echo '{"config":{"scan_mode":"binary","scan_level":"symbol"}} {"SBOM":{"go_version":"go1.2"}}'
		for flaw in $FLAWS; do
			IFS=: read -r name id function <<<"$flaw"
			[[ $name == "$program" ]] || continue
			echo "{\"osv\":{\"id\":\"$id\",\"summary\":\"about $id\"}}"
			echo "{\"finding\":{\"osv\":\"$id\",\"trace\":[{\"module\":\"m\"}]}}"
			[[ -z $function ]] || echo "{\"finding\":{\"osv\":\"$id\",\"trace\":[{\"module\":\"m\",\"function\":\"$function\"}]}}"
		done
	STUB
	chmod +x "$t"/deploy/ci/*.sh "$work"/bin/*

	# try NAME VERSION SUM NEWEST FLAWS FAIL_ON [WANT_FAIL...]: exactly these FAIL
	# lines, each given by its start, in order. A second run must print the same,
	# or the issue would get a comment every day.
	try() {
		local name=$1 out again code line i=0 good=1
		local -a got=()
		echo "download $3 https://pkgs.tailscale.com/stable/tailscale_$2_amd64.tgz" >"$t/deploy/ci/pins.txt"
		local -a run=(env PATH="$work/bin:$PATH" GITHUB_ACTIONS='' ARCHIVE="$work/archive.tgz" NEWEST="$4" FLAWS="$5" FAIL_ON="$6"
			"$t/deploy/ci/scan-image-inputs.sh")
		out=$("${run[@]}" 2>"$work/err")
		code=$?
		again=$("${run[@]}" 2>/dev/null)
		shift 6
		mapfile -t got < <(grep '^FAIL' <<<"$out")
		[[ ${#got[@]} -eq $# && $code -eq $(($# > 0)) && $again == "$out" ]] || good=0
		for line in "$@"; do
			[[ ${got[i]-} == "FAIL $line"* ]] || good=0
			i=$((i + 1))
		done
		# The rest of the report: what is accepted is listed, never silent.
		[[ $name != accepted* || $out == *'accepted for Tailscale 1.2.3: GO-1-1 in tailscaled: about GO-1-1'* ]] || good=0
		[[ $name != *'does not hold' || $out == *'note GO-1-9 is in a module of tailscaled, but not in the program: about GO-1-9'* ]] || good=0
		if [[ $good -eq 1 ]]; then
			ok "self-test: $name"
		else
			printf 'FAIL self-test: %s: exit code %s, want these failures: %s\n%s\n%s\n' "$name" "$code" "${*:-none}" "$out" "$(<"$work/err")"
			bad=1
		fi
	}
	local known='tailscale:GO-1-1:f tailscaled:GO-1-1:f tailscaled:GO-1-2:f' zeros
	zeros=$(printf '0%.0s' {1..64})
	try "neither accepted flaw is found" 1.2.3 "$sum" 1.2.3 '' '' \
		'GO-1-1 is accepted for Tailscale 1.2.3 but was not found' 'GO-1-2 is accepted for Tailscale 1.2.3 but was not found'
	try "accepted flaws only" 1.2.3 "$sum" 1.2.3 "$known" ''
	try "a flaw in a part that the program does not hold" 1.2.3 "$sum" 1.2.3 "$known tailscaled:GO-1-9:" ''
	try "an unknown flaw in each program" 1.2.3 "$sum" 1.2.3 "$known shelf:GO-1-7:f tailscale:GO-1-8:f tailscaled:GO-1-9:f" '' \
		'GO-1-7 in shelf: about GO-1-7' 'GO-1-8 in tailscale: ' 'GO-1-9 in tailscaled: '
	try "a flaw accepted for Tailscale is not accepted for Shelf" 1.2.3 "$sum" 1.2.3 "$known shelf:GO-1-1:f" '' 'GO-1-1 in shelf: '
	try "a flaw accepted for an older version" 1.2.3 "$sum" 1.2.3 "$known tailscaled:GO-1-3:f" '' 'GO-1-3 in tailscaled: '
	try "accepted flaws, and a newer stable Tailscale" 1.2.3 "$sum" 1.2.10 "$known" '' \
		'Tailscale 1.2.10 is out, and the pinned 1.2.3 has accepted flaws'
	try "the server names an older version" 1.2.3 "$sum" 1.2.2 "$known" ''
	try "the newest version is not a version" 1.2.3 "$sum" null "$known" '' 'cannot tell the newest stable Tailscale'
	try "the newest version cannot be read" 1.2.3 "$sum" 1.2.3 "$known" newest 'cannot tell the newest stable Tailscale'
	try "the download fails" 1.2.3 "$sum" 1.2.3 "$known" download 'cannot download https://pkgs.tailscale.com/'
	try "another checksum" 1.2.3 "$zeros" 1.2.3 "$known" '' 'https://pkgs.tailscale.com/stable/tailscale_1.2.3_amd64.tgz does not have the pinned checksum'
	try "no pin for Tailscale" 1.2.3 none 1.2.3 "$known" '' 'pins.txt: want one download pin for Tailscale'
	try "Shelf does not build" 1.2.3 "$sum" 1.2.3 "$known" build 'shelf: the release build failed'
	try "the scanner or its database fails" 1.2.3 "$sum" 1.2.3 "$known" 'scan tailscaled' 'tailscaled: govulncheck failed'
	try "the scanner says nothing" 1.2.3 "$sum" 1.2.3 "$known" 'empty shelf' "shelf: cannot read govulncheck's answer"
	try "the scanner's answer is cut short" 1.2.3 "$sum" 1.2.3 "$known" 'garbled tailscale' "tailscale: cannot read govulncheck's answer"

	# After an update, what was accepted for the old version counts again, and
	# the newest version no longer matters.
	mv "$work/tar/tailscale_1.2.3_amd64" "$work/tar/tailscale_1.2.4_amd64"
	tar -czf "$work/archive.tgz" -C "$work/tar" tailscale_1.2.4_amd64
	sum=$(sha256sum "$work/archive.tgz" | cut -d' ' -f1)
	try "after an update, the old version's flaws count" 1.2.4 "$sum" 1.2.5 "$known" '' \
		'GO-1-1 in tailscale: ' 'GO-1-1 in tailscaled: ' 'GO-1-2 in tailscaled: '
	try "after an update, nothing is accepted" 1.2.4 "$sum" 1.2.5 '' ''
	return $bad
}

case ${1-} in
--self-test)
	self_test || { echo "the scan's self-test FAILED"; exit 1; }
	echo "all scan self-tests ok"
	;;
'')
	version=
	scan_shelf
	scan_tailscale
	[[ $fails -eq 0 ]] || { echo "$fails check(s) FAILED"; exit 1; }
	echo "no flaw that is not accepted"
	;;
*)
	echo "usage: scan-image-inputs.sh [--self-test]" >&2
	exit 2
	;;
esac
