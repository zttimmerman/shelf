#!/usr/bin/env bash
# check-publish.sh runs publish-image.sh against stubs of docker and gh, because
# the publish job never runs for a pull request. "edge" must move only to the
# tip of main (docs/ci-gates.md).
#
# Usage: deploy/ci/check-publish.sh
# Needs no Docker. Prints ok or FAIL per check, and exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-publish.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
# Each stub logs its arguments, then fails if they hold FAIL_ON. Both want the
# token, and only where they read it.
cat >"$work/bin/docker" <<'STUB'
#!/usr/bin/env bash
call="${0##*/} $*"
echo "$call" >>"$CALLS"
[[ -z $FAIL_ON || $call != *"$FAIL_ON"* ]] || exit 1
case $call in
'docker login'*) [[ $(cat) == "$TOKEN" ]] ;;
'gh '*)
	[[ $call == 'gh api repos/o/shelf/git/ref/heads/main --jq .object.sha' && $GH_TOKEN == "$TOKEN" ]] || exit 1
	echo "a warning" >&2
	echo "$TIP" ;;
esac
STUB
cp "$work/bin/docker" "$work/bin/gh"
chmod +x "$work/bin/docker" "$work/bin/gh"

fails=0
new=$(printf 'a%.0s' {1..40}) old=$(printf 'b%.0s' {1..40})
sha=reg.example/o/shelf:sha-$new edge=reg.example/o/shelf:edge
# check NAME TIP FAIL_ON WANT_CODE [WANT_CALL...]: publishes commit $new. The
# calls are docker's, in order, without login and logout.
check() {
	local name=$1 tip=$2 fail_on=$3 want=$4 out code calls
	shift 4
	: >"$work/calls"
	out=$(env PATH="$work/bin:$PATH" CALLS="$work/calls" TIP="$tip" FAIL_ON="$fail_on" TOKEN=s3cr3t-m4rker \
		GITHUB_REPOSITORY=o/shelf GITHUB_SHA="$new" GITHUB_ACTOR=me "$repo/deploy/ci/publish-image.sh" reg.example/o/shelf 2>&1)
	code=$?
	calls=$(grep '^docker' "$work/calls" | grep -v '^docker log')
	if [[ $code -eq $want && $calls == "$(IFS=$'\n'; echo "$*")" ]] && ! grep -q s3cr3t-m4rker "$work/calls" - <<<"$out"; then
		printf 'ok   %s\n' "$name"
	else
		printf 'FAIL %s: exit code %s, want %s; or not these calls: %s; or the token leaked:\n%s\n%s\n' "$name" "$code" "$want" "$*" "$calls" "$out"
		fails=$((fails + 1))
	fi
}
move=("docker push $sha" "docker tag $sha $edge" "docker push $edge")
check "the tip of main: edge moves to the checked image" "$new" '' 0 "${move[@]}"
check "main has moved on: edge stays" "$old" '' 0 "docker push $sha"
check "the tip cannot be read: edge stays" "$new" 'gh api' 1 "docker push $sha"
check "the tip is not a commit: edge stays" '' '' 1 "docker push $sha"
check "the sha- push fails: edge stays" "$new" "push $sha" 1 "docker push $sha"
check "the tag fails: edge stays" "$new" 'docker tag' 1 "${move[@]:0:2}"
check "the edge push fails: so does the job" "$new" "push $edge" 1 "${move[@]}"
check "the login fails: nothing is pushed" "$new" 'docker login' 1
[[ $fails -eq 0 ]] || { echo "$fails check(s) FAILED"; exit 1; }
echo "all publish checks ok"
