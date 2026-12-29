---
title: 'Check what goes into the image: one Go version, required checksums, a daily scan (A6)'
type: chore
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: '44da688ea37d73a62626f50d137fe7359dbd7158'
route: 'full'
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

**Problem:** The image's inputs are checked less than Shelf's own code (F6, INV-15). The Dockerfile's Go version is not tied to the one CI scans. Removing a download's checksum, or adding a vendored file with none, fails no check. `tailscaled`, Shelf's whole identity source, is never scanned for known flaws, and nothing is scanned on a schedule.

**Approach:** Make `pins.txt` the one source for the Go version and for each download's checksum, and fail the lint gates on any difference. Require a checksum for every vendored file. Scan Shelf and the pinned Tailscale binaries every day with `govulncheck`, which Shelf already uses.

**Success signal:** Each of these fails a check on a pull request: another Go version in CI or a Dockerfile, a download without its pinned checksum, a vendored file without one. The scan runs daily on `main` and reports a flaw that is not yet known.

## Boundaries & Constraints

**Always:**
- INV-15: no new dependency or third-party action. Pins are exact, and a check that cannot run fails.
- INV-02: the checks are shell scripts, or Go tests that start no process.
- The scanned binaries are the ones the image holds: same address, same checksum, read from `pins.txt`.
- The scan is not a gate. A new flaw in Tailscale must not block a merge that has nothing to do with it.

- Decided 2026-12-29: the scan reports by a GitHub issue that mentions the author (`@zttimmerman`). There is one open issue at a time, and it gets a new comment only when the report changes. The author closes it. No issue is written for a pull request.
- Decided 2026-12-29: the seven flaws known in Tailscale 1.106.6 are accepted for that version only. While any flaw is accepted, a newer stable Tailscale is reported.

**Never:**
- Scanning Alpine's packages: that needs a new third-party scanner. The docs state the gap.
- Updating Tailscale or Go; signing or an SBOM (E05); a change to Shelf's own behavior.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| F6 | `GO_VERSION`, or either Dockerfile's `golang` tag, is not the `go` line in `pins.txt` | edited file | Lint gates fail | Names the file |
| F6 | The Dockerfile's digest is another Go than its tag says | built image | `check-image.sh` fails: Shelf was built by another Go | Names both versions |
| F6 | Checksum line missing, for another file, or not the pinned one | Dockerfile | Lint gates fail | Names the file |
| F6 | A download not in `pins.txt`, or by another command (`ADD` of an address, `wget`, `apk add`) | Dockerfile | Lint gates fail | Names the line |
| F6 | A `download` pin that no Dockerfile uses | `pins.txt` | Lint gates fail | Names the pin |
| F6 | A file in `web/static/` that is neither Shelf's own nor pinned, or differs from its pin | new or changed file | `go test ./web` fails | Names the file |
| F6 | Today's tree | unchanged | Every check passes | None |
| F6 | Scan finds only accepted flaws | daily run | Passes, and lists them | None |
| F6 | Scan finds any other flaw in Shelf, `tailscale` or `tailscaled` | daily run | Fails and reports by issue | Names the flaw and the program |
| F6 | Flaws are accepted and a newer stable Tailscale is out | daily run | Fails and reports | Names both versions |
| F6 | The scanner, the download or the flaw database fails | daily run | Fails and reports | Says what failed |

</frozen-after-approval>

## Code Map

- `deploy/ci/pins.txt` -- `go`, `require` and `sum` lines. Add `download <sha256> <address>`.
- `deploy/ci/check-lint-gates.sh` -- `pins_check DIR` reads `pins.txt` and refuses unknown lines; it runs on the repo, on the clean copy, and for each `expect=pins-check` fixture. The clean copy holds `deploy/` but not `.github/`: add `ci.yml` to its file list. A FAIL line must name the fixture's target.
- `deploy/ci/lint-fixtures/` -- one file per failure; the header line names the target, which the rest of the file replaces whole.
- `deploy/Dockerfile` -- the one download: `curl -fsSL -o FILE ADDRESS`, then `echo "SHA  FILE" | sha256sum -c -`. `deploy/dev/standin/Dockerfile` has the same `golang` base.
- `deploy/ci/check-image.sh` -- copies Shelf's binary to `$work/shelf`; `go version` on it gives the Go that built it. A digest wins over a tag, so only this proves the version.
- `web/htmx_pin_test.go` -- hashes the embedded htmx. Widen it to every file in `staticFS`; Shelf's own are `shelf.css` and `shelf.js`.
- `.github/workflows/ci.yml` -- job `vuln` installs `govulncheck` at `GOVULNCHECK_VERSION`. A new workflow file must pin the same version and Go: check that too.
- Tried here on 2026-12-29: `govulncheck -mode=binary` reads both Tailscale programs with full symbols. Seven flaws, all published 2026-12-08 or 09; six are fixed in Go 1.27.5 (Tailscale used 1.27.4), one in `pkg/sftp`. IDs: GO-2026-7037, 7038, 7039, 7049, 7051, 7052, 7077. 1.106.6 is the newest stable release.

## Tasks & Acceptance

**Execution:**
- [x] `deploy/ci/pins.txt`, `check-lint-gates.sh`, `lint-fixtures/` -- the Go version and download rules, with a fixture for each failure
- [x] `deploy/ci/check-image.sh` -- compare the Go that built Shelf with the pin
- [x] `web/htmx_pin_test.go` -- a checksum for every vendored file
- [x] `deploy/ci/scan-image-inputs.sh` -- download by pin, scan Shelf and both programs, compare with the accepted list; `--self-test` with stubs
- [x] `.github/workflows/scan.yml` -- daily, by hand, and on pull requests that change the scan or the Dockerfile; pinned as `ci.yml` is. A job of its own writes the issue: only it gets `issues: write`, it runs for the schedule and by hand only, and it runs neither the scanner nor what was scanned
- [x] `docs/ci-gates.md` -- the new checks, the scan, how to bump Go and Tailscale, and the Alpine gap

**Acceptance Criteria:**
- INV-15: WHEN a pull request changes a pin in only one of its places, a gate shall fail.
- WHEN the scan's self-test runs, it shall cover an accepted, an unknown and a failed scan.
- WHEN Tailscale is bumped, the accepted flaws of the old version shall no longer count.

## Implementation Notes

- The Dockerfile check is an allow list of instructions and `RUN` commands, not a list of banned download tools. It also wants the same `golang` digest in both Dockerfiles.
- `deploy/ci/report-scan.sh` is new: the issue logic, with its own `--self-test` against a stub of `gh`.
- A flaw in Tailscale counts if the program holds an affected function. Shelf's release build is stripped, so `govulncheck` counts any flaw in a module it uses.
- The issue is written only for runs on `main`.
- After the review: workflows may use only commit SHAs and exact tool versions, and the accepted flaws double as a check that the scan still sees flaws.

## Plan Change Log

## Review Triage Log

2026-12-29, thorough: 47 findings. Verdicts: 27 medium, 3 false, 16 low, 1 high. Routes: 33 patch, 14 reject.

| Lens | Finding | Verdict | Route | Evidence |
|---|---|---|---|---|
| blind | Workflow check compares versions but accepts a mutable one | medium | patch | `re_action`/`re_tool` only compare; `@v1` used everywhere passes. |
| blind | Quoted `uses`, `go run @latest`, two installs on a line, `container:` pass | medium | patch | Only the end of the line and unquoted forms are read. |
| blind | `scan.yml` header claims the Go environment is compared | medium | patch | No GO* key but GO_VERSION is read. |
| blind | Tailscale bump breaks a fixture the docs do not name | medium | patch | `pins-docker-checksum-not-pinned` holds the current address and checksum. |
| blind | Failure branches without a fixture; no negative test in `check-image.sh` | medium | patch | Fixtures added. `check-image.sh` uses `want`, a plain comparison; a failing image needs Docker and another base. A missing Dockerfile cannot be expressed as a fixture. |
| blind | A newer Tailscale is reported only while flaws are accepted; module version may be `(devel)` | false | reject | The first is the author's decision. The binary records `tailscale.com v1.106.6` (`go version -m`). |
| blind | Accepted flaws lack reasons, cover both programs, never go stale | medium | patch | Stale lines now fail. Accepting the seven per Tailscale version is the author's decision. |
| blind | Findings without a function are dropped silently | medium | patch | `select(.trace[0].function)` leaves no sign; now a note. |
| blind | Fails, recovers, fails the same way: no new comment | low | reject | The author decided on a comment only when the report changes, and the issue is still open. |
| blind | Nothing notices if the schedule stops | medium | patch | Documented. The 60-day stop is for public repos; this one is private. |
| blind | `paths` omits `build-release.sh`, `go.mod`, `go.sum` | medium | patch | `build-release.sh` added. A module change also edits `pins.txt`, which is listed. |
| blind | A pull request that edits a pin can go red for an unrelated flaw | low | reject | The scan is outside `gates`, and the approved plan asks for it on these pull requests; a pin change is when its result matters. |
| blind | Scans what `main` would build, not the published image | medium | patch | Documented under Not covered. |
| blind | Build files found by name; compose `image:` unread; exemption by array position | medium | patch | The exemption is by name now. The compose file has no `image:` line. |
| blind | A Go image under another name passes; docs overstate `check-image.sh` | low | patch | Docs corrected. A digest and the author's review still apply to another image. |
| edge | Tailscale bump breaks a fixture | medium | patch | Same as above. |
| edge | A leftover file in `.github/workflows` fails the check | low | patch | `find -type f` reads any name. |
| edge | Quoted action is not counted | medium | patch | Same as above. |
| edge | `uses` without @, `docker://`, `container:` | medium | patch | Same as above. |
| edge | Two installs on one line | medium | patch | Same as above. |
| edge | `go run @latest`, `*_VERSION: latest` | medium | patch | Same as above. |
| edge | `-toolexec`, `--to-command` run other commands | medium | patch | Allowed commands are matched by prefix. |
| edge | `nested_modules[0]` | medium | patch | Same as above. |
| edge | Compose `image:` or inline Dockerfile | low | reject | None exists in `compose.yaml`; the stand-in is never shipped. |
| edge | Module-level findings dropped | medium | patch | Same as above. |
| edge | Recurrence with the same report | low | reject | Same as above. |
| edge | 60 days without activity | false | reject | Applies to public repos; this one is private. |
| edge | `paths` omits `build-release.sh` | medium | patch | Same as above. |
| edge | Renamed test is cited in the htmx ADR | low | patch | Cited at the ADR's Story 1.5 line; one line added there. |
| edge | Claim: a fixture for each failure | medium | patch | Same as above. |
| edge | `GOTOOLCHAIN` or `container:` can change CI's Go | medium | patch | Now compared, and refused. |
| edge | `//go:embed` omits names starting with . or _ | low | reject | Such a file is not in the binary, so nothing vendored ships. |
| gap | No test that identical scans print identical reports | medium | patch | Pre-verified. `try` runs twice. |
| gap | Flaw detection is tested only against a stub | high | patch | Pre-verified. The accepted flaws now act as a check on the real scanner. Shelf's stripped binary is not covered by it; the `vuln` gate reads Shelf's source. |
| gap | No fixture for parser directives | medium | patch | Pre-verified. Added. |
| gap | Bump procedure omits a fixture | medium | patch | Same as above. |
| gap | `.fuse_hidden` leftover could be committed | low | reject | Not part of the change; not staged. |
| intent | Wrong digest in both Dockerfiles is caught only by an untested line | low | reject | `want` compares two strings; the passing case runs in CI. |
| intent | Schedule and issue job first run after the merge | low | reject | Cannot run before. A manual run on `main` follows; the issue job needs a failing scan. |
| intent | Shelf is rebuilt, not taken from the image | low | patch | Documented under Not covered. |
| intent | Module-level findings | medium | patch | Same as above. |
| intent | Red scan on a pin change | low | reject | Same as above. |
| intent | A closed issue is replaced while the scan fails | false | reject | Documented behavior; one open issue at a time. |
| intent | Vendored code outside `web/static/`, or pasted into Shelf's files | low | reject | The matrix names `web/static/`; pasted code is for review. |
| intent | Architecture table and ADR copies are not compared | low | reject | Documented; no build reads them. |
| intent | `pins.txt` header overstates what is scanned | low | patch | Only the Tailscale line is read. |
| intent | Bump breaks a fixture | medium | patch | Same as above. |

## Design Notes

- Accepted flaws are listed with the Tailscale version they were accepted for, so an update empties the list by itself.
- Accepted flaws are silent, so nothing would say when an update fixes them. The scan therefore also asks Tailscale's download server for the newest stable version, and reports it while any flaw is accepted.
- The download rule allows only the exact two-line form that the Dockerfile uses. Anything else fails, instead of being guessed at.

## Verification

**Commands:**
- `go vet ./... && go test ./...` -- expected: pass
- `deploy/ci/check-lint-gates.sh` -- expected: all ok (2 minutes here)
- `deploy/ci/scan-image-inputs.sh` and `--self-test` -- expected: pass, with the accepted flaws listed
- `shellcheck deploy/ci/*.sh` -- expected: clean
- CI on the pull request, then one scan run by hand on `main` -- expected: pass
