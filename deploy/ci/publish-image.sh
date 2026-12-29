#!/usr/bin/env bash
# publish-image.sh pushes the image that check-image.sh has just built and
# checked, as "sha-<commit>", for Unraid to pull (docs/ci-gates.md). It pushes
# the same image as "edge" only if the commit is the tip of main right now, so
# running an old workflow again cannot move "edge" back. If it cannot tell, it
# fails and leaves "edge" alone. Only the publish job in ci.yml runs it, after a
# merge and every gate. check-publish.sh tests it.
#
# Usage: TOKEN=... deploy/ci/publish-image.sh <registry/owner/name>
# Needs Docker, gh, GITHUB_REPOSITORY, GITHUB_SHA and GITHUB_ACTOR, and the
# image <registry/owner/name>:sha-<commit> in Docker.
set -uo pipefail

image=${1:?usage: publish-image.sh <registry/owner/name>}
: "${TOKEN:?}" "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GITHUB_ACTOR:?}"
log=$(mktemp) && tip_file=$(mktemp) || exit 1
trap 'docker logout "${image%%/*}" >/dev/null 2>&1; rm -f "$log" "$tip_file"' EXIT

# step NAME COMMAND...: a failure is also an annotation, which can be read
# without access to the job's log.
step() {
	local name=$1 msg
	shift
	if "$@" 2>&1 | tee "$log"; then
		printf 'ok   %s\n' "$name"
		return
	fi
	msg="$name failed:"$'\n'"$(tail -n 25 "$log")"
	printf 'FAIL %s\n' "$name"
	msg=${msg//%/%25} msg=${msg//$'\r'/%0D} msg=${msg//$'\n'/%0A}
	printf '::error::%s\n' "$msg"
	exit 1
}
login() { docker login "${image%%/*}" --username "$GITHUB_ACTOR" --password-stdin <<<"$TOKEN"; }

# read_tip puts the commit that main is at in tip_file, apart from any warning.
read_tip() { GH_TOKEN=$TOKEN gh api "repos/$GITHUB_REPOSITORY/git/ref/heads/main" --jq .object.sha >"$tip_file"; }

step "registry login" login
step "push sha-$GITHUB_SHA" docker push "$image:sha-$GITHUB_SHA"
step "read the tip of main" read_tip
tip=$(<"$tip_file")
if [[ ! $tip =~ ^[0-9a-f]{40}$ ]]; then
	step "read the tip of main: '$tip' is not a commit" false
elif [[ $tip != "$GITHUB_SHA" ]]; then
	printf '::notice::edge stays as it is: main is at %s now\n' "$tip"
	exit 0
fi
step "tag edge" docker tag "$image:sha-$GITHUB_SHA" "$image:edge"
step "push edge" docker push "$image:edge"
