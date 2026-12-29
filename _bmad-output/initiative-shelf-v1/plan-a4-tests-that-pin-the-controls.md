---
title: 'Tests that fail if a working control is removed, and the race detector in CI (A4)'
type: chore
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: 'c00b1d706b0f41be60a5ae27bb11dd644d465ee6'
route: 'oneshot'
route_source: 'auto'
risk: 'low'
review: 'thorough'
review_source: 'pinned'
lenses_ran: ['blind-hunter', 'edge-case-hunter', 'verification-gap', 'intent-alignment']
review_loop_iteration: 0
context: ['docs/security-invariants.md', 'docs/ci-gates.md']
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** Five controls work, but no test would notice if one were removed or loosened (F5): the app passing `read_only` to the route registry, the size of the server limits (threat D2), the public-route allowlist (INV-03), the server error log's wiring (INV-14), and the app's error page wiring. CI also never runs the race detector (F16).

**Approach:** Add tests of the wiring and of the exact values, written out in the tests, not read from the code. Run `go test -race` in CI for both modules. No production code changes.

**Success signal:** Removing or loosening each control, one at a time, fails a test. CI runs the race detector and passes.

</frozen-after-approval>

## Implementation Notes

- The change is tests and one CI step for each module, about 130 lines, so it takes the short route.
- 2026-12-29: ten mutations, run in a throwaway copy, each failed a test: `ReadOnly` not passed; the header limit at 1 GiB, and unset; each of the four timeouts ten times longer; a third public pattern; `ErrorLog` removed; no error page for the app. `go test -race` found no race in either module.
- The race step is in the `test` job, so the `gates` job needs no change. The detector needs cgo, which the step turns on for itself only. The release build and the normal tests stay without it.

## Review Triage Log

**Pass 1, thorough (2026-12-29):** 0 high, 0 medium, 10 low, 5 false, 0 maybe-false. BH is the blind hunter, EC the edge-case hunter. The verification-gap reviewer found nothing, and the intent auditor filed no defect.

| Finding | Verdict | Route | Evidence and action |
|---|---|---|---|
| BH: no list of the app's public routes | low | patch | Real: the audit compares patterns, not methods. `TestPublicRoutes` added |
| EC: the same, `POST /healthz` as a public change route | low | patch | As above. `TestHeadersOnEveryResponse` also catches that one |
| BH: `TestServerErrorLog` sends only a panic | low | patch | Real: an ordinary message could be lost unnoticed. Both are now checked in full |
| BH: `TestErrorPages` takes the last request line | low | patch | Real if a request is added. It now requires exactly one line from the app |
| BH: "the only steps that use cgo" in `ci-gates.md` | low | patch | Real: `check-release-build.sh --self-test` also uses cgo. Reworded |
| BH: the plan says one CI step, and lists no mutations | low | patch | Real. Notes corrected |
| BH: `TestServerErrorLog` does not go through `run` | low | reject | Real, but `run` builds both servers only with `newServer`, and nothing a client sends makes net/http log dependably |
| BH: three timeouts are not checked on `run`'s servers | low | reject | As above. A live test would take minutes |
| BH: the CI comment does not mention Landlock under cgo | low | reject | Real, but `check-landlock.sh` tests Landlock without cgo, and no other test restricts the process |
| BH: the retrospective and threat model still list the gaps | low | reject | The retrospective is a dated record, and action A10 owns the threat model |
| BH: tests with a 2 s limit may fail under `-race` | false | reject | Measured with 12 copies at once: at most 0.05 s and 0.27 s. The slow-header test waits on a timer and has 3 s of slack |
| EC: the same, `TestBrowseManyFiles` | false | reject | As above |
| EC: the same, `TestStartsFast` | false | reject | As above |
| BH: `TestErrorPages` checks one status | false | reject | One argument in `run` sets the page for every status, and `internal/web` tests the others. Renamed to `TestErrorPage` |
| BH: `TestReadOnlyReachesRegistry` sends no request | false | reject | It tests the wiring. `TestReadOnlyLeavesOutChangeRoutes` already sends the request and gets 404 |

## Verification

**Commands:**
- `go vet ./... && go test ./...` -- expected: pass
- `CGO_ENABLED=1 go test -race ./...`, here and in `deploy/dev/standin` -- expected: pass
- Each control removed or loosened in turn, then `go test` on its package -- expected: a failure each time
