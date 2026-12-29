---
title: 'Publish the image that was tested, and never move edge backwards (A5)'
type: bugfix
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: 'ffa27397a98110ecf5bb53eb3fb83e025ec1fa14'
route: 'oneshot'
route_source: 'auto'
risk: 'medium'
review: 'thorough'
review_source: 'pinned'
lenses_ran: ['blind-hunter', 'edge-case-hunter', 'verification-gap', 'intent-alignment']
review_loop_iteration: 0
context: ['docs/security-invariants.md', 'docs/ci-gates.md']
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** Re-running an older `main` workflow pushes that commit as `edge`, so Unraid would downgrade at its next update (F4). All `main` runs share one concurrency group, and GitHub cancels an older pending run, so after quick merges a commit can miss its gates and its `sha-` image (F4). `publish` rebuilds the image and repeats only the stand-in checks on it, so the published image is not the one that was tested (F6).

**Approach:** Push `edge` only when the commit is the tip of `main` at that moment; otherwise push only `sha-<commit>`. Give each `main` commit its own concurrency group. In `publish`, run every image check on the very image that is then pushed. Add no third-party action, and give the registry token only to the step that pushes.

**Success signal:** A test on every pull request shows that a commit which is not the tip pushes no `edge`, and that nothing is pushed as `edge` if the tip cannot be read. After the merge, `publish` runs all image checks and pushes that image.

</frozen-after-approval>

## Implementation Notes

- `publish` builds and checks the image again in its own job, and pushes that one. Handing over the image from the `image` job would need two more third-party actions, or a registry token in a job that runs on pull requests.
- `check-image.sh` is the only place that builds the image. Given a name it keeps the image under it, so pull requests test the same path.
- If a newer merge fails its gates, `edge` stays where it was. That is what "only from the tip" means.
- Docker does not run here, so `check-image.sh` runs only in CI. `check-publish.sh` uses stubs and runs anywhere.
- A run uses the scripts of its own commit. Runs from before this change still move `edge` without a check, for as long as GitHub lets them run again (30 days). The docs say not to.

## Review Triage Log

**Pass 1, thorough (2026-12-29):** 0 high, 9 medium, 20 low, 0 false, 0 maybe-false. BH is the blind hunter, EC the edge-case hunter, VG the verification-gap reviewer, IA the intent auditor.

| Finding | Verdict | Route | Evidence and action |
|---|---|---|---|
| BH, EC, VG, IA: runs from before this change still move `edge` back (4 findings) | medium | patch (docs) | Real: a run uses its own commit's scripts. No code can fix it. The docs now say so, and it goes in the report |
| BH, EC, VG, IA: no test that `edge` is the checked image (4) | medium | patch | Real: only pushed names were compared. The test now wants the exact calls, in order |
| VG: the stub answers any `gh` call | medium | patch | Real: a wrong branch or a missing token would pass. The stub now takes only the right call, with the token |
| BH: the same, and the login's password | low | patch | As above |
| VG: no test that `check-image.sh` leaves the image | low | patch | Real: `publish` would fail. The `image` job now inspects it and its revision |
| BH: nothing compares the image's revision with the commit | low | patch | As above |
| BH: failures of the last two steps are untested | low | patch | Real. Two cases added |
| BH, EC, IA: the actions get the job's write token too (3) | low | patch | Real: `setup-go` takes it by default. It now gets none. `checkout` needs it, and the docs say so |
| BH: a failed image keeps its name | low | patch | Real. It is kept only if every check passes |
| BH, EC, VG: a warning from `gh` spoils the tip (3) | low | patch | Real, and it fails closed. The tip is now read apart from warnings |
| BH: the "not a commit" message hides the value | low | patch | Real. The value is in the message |
| BH: the `check-image.sh` docs lack the image name | low | patch | Real. Added |
| BH: the source label is fixed in the script | low | patch | Real. It comes from `GITHUB_REPOSITORY` again |
| BH: `edge` can stay old without a sign | low | patch | Real. The docs say it, and the run shows a notice |
| BH, EC: running again replaces the `sha-` image (2) | low | defer | Real, and older than this change. In deferred work |
| BH, EC: the check of the tip and the push are not one action (2) | low | reject | Real, but the newer run needs several minutes of gates in between, and the push takes seconds. Queueing the jobs would bring back cancelled runs |
| BH: CI does not run `shellcheck` | low | reject | Real, and older than this change |

## Verification

**Commands:**
- `deploy/ci/check-publish.sh` -- expected: all ok
- `shellcheck deploy/ci/*.sh` -- expected: clean
- CI on the pull request, then the `publish` job on `main` -- expected: pass
