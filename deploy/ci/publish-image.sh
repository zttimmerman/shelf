#!/usr/bin/env bash
# publish-image.sh builds the production image, runs X-8 and X-9 on it, and
# pushes it as "edge" and "sha-<commit>" for Unraid to pull (docs/ci-gates.md).
# Only the publish job in ci.yml runs it, after a merge and every gate.
#
# Usage: TOKEN=... deploy/ci/publish-image.sh <registry/owner/name>
# Needs Docker, and GITHUB_REPOSITORY, GITHUB_SHA and GITHUB_ACTOR.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
image=${1:?usage: publish-image.sh <registry/owner/name>}
: "${TOKEN:?}" "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GITHUB_ACTOR:?}"
log=$(mktemp) || exit 1
trap 'docker logout "${image%%/*}" >/dev/null 2>&1; rm -f "$log"' EXIT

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

step "build" docker build --file "$repo/deploy/Dockerfile" \
	--label "org.opencontainers.image.source=https://github.com/$GITHUB_REPOSITORY" \
	--label "org.opencontainers.image.revision=$GITHUB_SHA" \
	--tag "$image:edge" --tag "$image:sha-$GITHUB_SHA" "$repo"
step "no stand-in in the image" "$repo/deploy/ci/check-release-exclusion.sh" --image "$image:edge"
step "registry login" login
step "push sha-$GITHUB_SHA" docker push "$image:sha-$GITHUB_SHA"
step "push edge" docker push "$image:edge"
