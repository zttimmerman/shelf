#!/usr/bin/env bash
# report-scan.sh tells the author that the daily scan failed, by a GitHub issue
# that mentions them (docs/ci-gates.md). There is one open issue at a time: it
# gets a comment only when the report differs from the last one written there.
# The author closes it; if the scan still fails, the next run opens a new one.
# It runs in a job of its own in .github/workflows/scan.yml, the only one that
# may write issues, and gets the report as text.
#
# Usage: GH_TOKEN=... REPORT=... RUN_URL=... deploy/ci/report-scan.sh [--self-test]
# Needs gh, jq and GITHUB_REPOSITORY. An empty REPORT means that the scan did not
# get far enough to write one. --self-test runs it against a stub of gh.
set -uo pipefail

title='The scan of what goes into the image failed'
author='@zttimmerman'
bot='github-actions[bot]' # who GITHUB_TOKEN writes as

die() { printf '::error::%s\n' "$*"; exit 1; }

report() {
	: "${GH_TOKEN:?}" "${GITHUB_REPOSITORY:?}" "${RUN_URL:?}"
	local text hash body issues number old last issues_path="repos/$GITHUB_REPOSITORY/issues"
	# Without these characters the text cannot end the code block it goes in,
	# where nothing is a mention or a link, or pass for the marker below it.
	text=$(tr -d '~<>' <<<"${REPORT:-The scan stopped before it could write a report. See the run.}" | head -c 50000)
	hash=$(sha256sum <<<"$text" | cut -d' ' -f1)
	body="$author the scan failed in [this run]($RUN_URL). See \"The daily scan\" in docs/ci-gates.md. Close this issue when it is dealt with.

~~~text
$text
~~~

<!-- scan-report $hash -->"

	# If GitHub cannot be read, nothing is written: it could be a second issue.
	issues=$(gh api --paginate "$issues_path?state=open&per_page=100") || die "cannot list the open issues"
	number=$(jq -rs --arg title "$title" --arg bot "$bot" \
		'[add[] | select(.title == $title and .user.login == $bot and (has("pull_request") | not)) | .number] | min // empty' <<<"$issues") ||
		die "cannot read the list of open issues"
	if [[ -z $number ]]; then
		gh api "$issues_path" -f "title=$title" -f "body=$body" --jq .html_url || die "cannot open an issue"
		return
	fi
	old=$(gh api "$issues_path/$number" && gh api --paginate "$issues_path/$number/comments?per_page=100") || die "cannot read issue $number"
	last=$(jq -rs --arg bot "$bot" 'flatten | .[] | select(.user.login == $bot) | .body' <<<"$old" |
		sed -nE 's/^<!-- scan-report ([0-9a-f]{64}) -->\r?$/\1/p' | tail -n 1)
	if [[ $last == "$hash" ]]; then
		echo "issue $number already has this report"
		return
	fi
	gh api "$issues_path/$number/comments" -f "body=$body" --jq .html_url || die "cannot comment on issue $number"
}

self_test() {
	local work bad=0 state
	work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-report.XXXXXX") || return 1
	mkdir "$work/bin"
	# The stub keeps the issues in one file, and logs each write.
	cat >"$work/bin/gh" <<-'STUB'
		#!/usr/bin/env bash
		shift
		[[ $1 != --paginate ]] || shift
		path=$1 title='' body=''
		shift
		[[ -z $FAIL_ON || $path != *"$FAIL_ON"* ]] || exit 1
		for arg; do
			case $arg in title=*) title=${arg#title=} ;; body=*) body=${arg#body=} ;; esac
		done
		user='{"login":"github-actions[bot]"}'
		case $path in
		repos/o/r/issues) filter='. + [{number: (length + 1), state: "open", title: $title, body: $body, user: $user, comments: []}]' ;;
		repos/o/r/issues/*/comments) n=${path%/comments} filter='map(if .number == ($n | tonumber) then .comments += [{body: $body, user: $user}] else . end)' ;;
		'repos/o/r/issues?state=open&per_page=100') exec jq 'map(select(.state == "open"))' "$STATE" ;;
		repos/o/r/issues/*/comments\?per_page=100) n=${path%/comments*} && exec jq --argjson n "${n##*/}" '.[] | select(.number == $n) | .comments' "$STATE" ;;
		repos/o/r/issues/*) exec jq --argjson n "${path##*/}" '.[] | select(.number == $n)' "$STATE" ;;
		*) exit 1 ;;
		esac
		jq --arg title "$title" --arg body "$body" --argjson user "$user" --arg n "${n##*/}" "$filter" "$STATE" >"$STATE.new" && mv "$STATE.new" "$STATE"
	STUB
	chmod +x "$work/bin/gh"
	state=$work/state
	echo '[]' >"$state"
	# try NAME REPORT FAIL_ON WANT_CODE WANT: WANT is each issue's state and its
	# number of comments.
	try() {
		local out code got
		out=$(env PATH="$work/bin:$PATH" STATE="$state" FAIL_ON="$3" GH_TOKEN=x GITHUB_REPOSITORY=o/r REPORT="$2" \
			RUN_URL="https://example.com/$RANDOM" "$0" 2>&1)
		code=$?
		got=$(jq -r 'map("\(.state) \(.comments | length)") | join(", ")' "$state")
		if [[ $code -eq $4 && $got == "$5" ]]; then
			printf 'ok   self-test: %s\n' "$1"
		else
			printf 'FAIL self-test: %s: exit code %s, want %s; issues "%s", want "%s"\n%s\n' "$1" "$code" "$4" "$got" "$5" "$out"
			bad=1
		fi
	}
	edit() { jq "$1" "$state" >"$state.new" && mv "$state.new" "$state"; }

	try "the open issues cannot be listed: nothing is written" one 'state=open' 1 ''
	edit '[{number: 1, state: "open", title: "'"$title"'", body: "", user: {login: "someone"}, comments: []}]'
	try "somebody else's issue with the same title is not used" one '' 0 'open 0, open 0'
	edit '.[1:] | map(.number = 1)'
	try "the same report: no comment" one '' 0 'open 0'
	try "the issue cannot be read: nothing is written" two 'issues/1' 1 'open 0'
	try "another report: a comment" two '' 0 'open 1'
	try "the same report as in the last comment" two '' 0 'open 1'
	try "back to the first report: a comment" one '' 0 'open 2'
	edit '.[0].comments += [{body: "<!-- scan-report '"$(printf '0%.0s' {1..64})"' -->", user: {login: "someone"}}]'
	try "a comment by somebody else does not count" one '' 0 'open 3'
	edit '.[0].state = "closed"'
	try "the author closed the issue: a new one" one '' 0 'closed 3, open 0'
	try "no report: a comment says so" '' '' 0 'closed 3, open 1'
	# shellcheck disable=SC2016 # not for the shell
	try "a report that tries to leave its block" $'~~~\n@someone\n<!-- scan-report x -->' '' 0 'closed 3, open 2'
	if jq -e '.[1].comments[0].body | startswith("@zttimmerman ") and contains("stopped before it could write a report")' "$state" >/dev/null &&
		jq -e '.[1].comments[1].body | [scan("~~~")] | length == 2' "$state" >/dev/null; then
		echo "ok   self-test: the text mentions the author, and the report stays in its block"
	else
		echo "FAIL self-test: the text is not as wanted: $(<"$state")"
		bad=1
	fi
	rm -rf "$work"
	return $bad
}

case ${1-} in
--self-test) self_test || { echo "the report's self-test FAILED"; exit 1; } ;;
'') report ;;
*) echo "usage: report-scan.sh [--self-test]" >&2; exit 2 ;;
esac
