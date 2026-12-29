---
epic: epic-sign-in-and-browse
date: 2026-12-28
verdict: accepted-with-open-items
criteria: declared
headless: false
---

# Retrospective: Sign in and browse

The epic is **accepted with open items**, by the author's decision on 2026-12-28. The product works, and its security controls held up in every check made here. One `Done when` item, the interim install time, was never recorded, and the author waived it (see [Acceptance verdict](#acceptance-verdict)). The review also found one real bug, a listing that sometimes fails on Unraid, and a red CI run on `main` that nobody noticed.

## Epic summary

[Sign in and browse](epic-sign-in-and-browse.md) is the first epic of Shelf v1, so there is no earlier retrospective. All 12 tickets are finished. All 12 are at `built`, and none has been called done. `pending_tickets` is empty.

| Ticket | Commit range | Code and docs lines added |
|---|---|---|
| 1.1 Dependency ADRs | `5e5d642..6078981` | 0 (ADRs only) |
| 1.2 Stand-in ADR, 1.3 Landlock ADR, 1.4 Audit rotation ADR | `6078981..f19efeb` (shared baseline, parallel branches) | 4 |
| 1.10 CI gates | `f19efeb..94428bd` | 2,727 |
| 1.5 Safe config | `94428bd..0dc4482` | 2,668 |
| 1.11 Identity stand-in | `0dc4482..9951bcb` | 1,656 |
| 1.12 Audit log | `9951bcb..c3bc6a6` | 2,060 |
| 1.6 Sign-in | `c3bc6a6..5b058fd` | 2,349 |
| 1.7 Container | `5b058fd..65fa074` | 1,442 |
| 1.8 Browse and sort | `65fa074..9d67916` | 3,160 |
| 1.9 Search | `9d67916..69cb8fb` (end inferred) | 1,126 |

Lines outside `_bmad*`, from `git_evidence.py`. The ranges are contiguous: each runs from one plan's baseline to the next. Every merge was measured.

**Trace:** `tickets.py trace` is clean. All 57 requirements are covered, all 12 invariants are claimed, and every ticket has a plan. OKR-1 is parked until E05. OKR-2 maps to 1.7, and OKR-5 to 1.5 and 1.8.

**Evidence read:** the epic file, trace, all 12 plans (for 1.1 to 1.4, their notes, triage and verification), the story files of 1.6 to 1.9, the status of the five ADRs, the CI gates review, deferred work, the threat model, the invariants, all production Go code, GitHub check results, and the author's messages in the session logs.

**Narrowed or missing:**
- The other story files were read only through their plans.
- GitHub Actions job logs cannot be read: the App gets a 403.
- Not run here: the Docker checks, the full lint-gate script, and enforced Landlock. Their evidence is the green CI run on `69cb8fb`.

## Findings

"Reproduced" means that it was made to happen during this retrospective. "Read" means that the code shows it. Each finding has a disposition for this case, then what would prevent the next one.

### Fix now

**F1. A listing sometimes fails with a 500 on Unraid's filesystem, because of one entry.** Reproduced.
- `list` gives up on the whole directory if one entry's stat fails ([fsroot.go:152-161](../../../../internal/fsroot/fsroot.go)).
- On the user share, `TestLinkRace` failed once in 708 runs with `fstatat: stale file handle`. A reviewer saw the same at 1 in 376. With the release binary, 839 listings during plain file replacement all passed, so it is rare.
- A folder that is readable but not enterable (mode 0444) fails every time, while search still lists its names.
- Story 1.8's review rejected this as needing "a dead mount or bad inode". Story 1.9 then met the same `ReadDir` behavior and worked around it for search only ([search.go:119-141](../../../../internal/fsroot/search.go)).
- `List` also takes no context and has no limit. A slow listing is cut off after 60 s but logged as 200, and 300,000 entries allocated about 546 MB.
- *Prevention:* when a story finds a fault in shared code, it fixes or records every caller.

**F2. Some configs start cleanly, then refuse everyone.** Reproduced.
- `trusted_proxies = ["::1"]` is documented as valid ([config.md:67](../../../../docs/config.md)), but Serve always connects from `127.0.0.1`. The listed login got 403, and no log line named the setting.
- A login that is not plain ASCII is accepted by config and can never match ([config.go:391-396](../../../../internal/config/config.go), [identity.go:55-66](../../../../internal/identity/identity.go)). `config.md` explains the encoding, but nothing refuses the wrong form.
- This is a gap between tickets: 1.5 set the proxy rule, 1.6 the login rule, and 1.7 moved the listener.
- *Prevention:* a ticket that changes an address or format rechecks the config rules that depend on it.

**F3. `main` went red on 2026-12-27 and nobody noticed.** The `test` job failed on `e4ec8d8`, a docs-only merge, after passing on its pull request.
- `publish` was skipped, and the next merge passed. No plan, note or session message mentions it.
- So a test is intermittent in CI. Which one is unknown, because the job log cannot be read. F1's test is a candidate, but it was never seen to fail off the Unraid share.
- `main` has no branch protection, so the `gates` check is required by agreement only.
- *Prevention:* watch the `main` run after each merge, and give the App read access to Actions.

**F4. Publishing can move `edge` backwards, and may skip a commit.** Read.
- Re-running an older `main` workflow pushes that commit as `edge` ([publish-image.sh:40](../../../../deploy/ci/publish-image.sh)). Unraid would then downgrade at its next update.
- All `main` runs share one concurrency group ([ci.yml:18-20](../../../../.github/workflows/ci.yml)), and GitHub cancels an older *pending* run. After quick merges, a commit can miss its gates and its `sha-` image.
- *Prevention:* none beyond the fix.

**F5. Five controls work, but their tests would not notice if they were removed.** Reproduced by mutation.
- **`read_only`:** nothing tests that the app passes it to the route registry ([web.go:31](../../../../internal/web/web.go)). E04 would inherit the hole.
- **Server limits (D2):** tested only as greater than zero ([run_test.go:620-625](../../../../cmd/shelf/run_test.go)). A 1 GiB header limit passed.
- **Public routes (INV-03):** the allowlist is compared only with itself ([routes.go:33](../../../../internal/authz/routes.go)).
- **Server error log (INV-14) and the app's error page:** the wiring in [run.go](../../../../cmd/shelf/run.go) is untested.
- *Prevention:* for each control, test the wiring as well as the helper.

**F6. The image's inputs are checked less than Shelf's own code.** Read, except the checksum and vendored-file cases, which were reproduced.
- The Dockerfile's Go version is not tied to the version that CI scans.
- Removing the Tailscale checksum line fails none of the checks that run without Docker.
- A second vendored file under `web/static/` needs no checksum. E02 is likely to add one.
- `tailscaled`, Shelf's whole identity source, and Alpine are never scanned for known flaws, and no scan runs on a schedule.
- `publish` rebuilds the image and reruns only the stand-in checks on it, so the published image is not the one that was tested.
- *Prevention:* treat the image as a dependency list under INV-15.

**F7. Shelf does not warn if its user can replace `shelf.toml` through the directory.** Reproduced.
- Only the file's owner and mode are checked ([config.go:161-175](../../../../internal/config/config.go)). The Dockerfile and `install.md` both say that whoever owns `/config` can swap the file (E2).
- The author's server is safe: the results in story 1.7's Notes show Shelf's user cannot write the file, but they do not give the directory's owner.
- *Prevention:* none beyond the fix.

**F8. Shelf misses some mounts that expose `/config`, though it has the code to see them.** Partly reproduced, with made-up mount data.
- The private-folder check compares directories only ([private.go](../../../../internal/fsroot/private.go)). The nested-folder check, added later, also compares mount sources ([nested.go](../../../../internal/fsroot/nested.go)). Using it here would catch a mount of all of `appdata`, or of `/config/tailscale`.
- *Prevention:* as F1.

**F9. A nested-folder warning can hide a second one.** Reproduced. The `switch` in `warnNested` stops at "view", so a "modify" excess on the same pair is not logged ([run.go:189-195](../../../../cmd/shelf/run.go)). It matters from E04.

**F10. The documents have drifted from what was built.** Read.
- The [threat model](../../threat-model.md) still says "There is no code yet, so every row is unverified". E01's rows now have running tests. The architecture spine also says "no code yet".
- The epic and story 1.7 still say 60 MB (E01-REQ-37). The author set 150 MB on 2026-12-25.
- [ci-gates.md:113](../../../../docs/ci-gates.md) says gate changes need the author's review. The author has since decided that a green run is enough.
- `config.md` promises a line and column for an unknown key, but a wrong-case key gets none. It also suggests changing `files_port`, which the container's fixed Serve setup does not support.
- Story 1.7's Notes say that port 8443 was not opened again after a restart. The author reported that it was, with the expected 404, in the 1.7 build session.
- Story 1.7's plan says "no registry push". Pull request 20 added one, because the author wanted Unraid to pull the image. The plan was not amended.

### Defer

| # | Finding | Evidence | When |
|---|---|---|---|
| F11 | INV-13 names a route-audit check that every change route writes an audit entry. It does not exist: a change route that audits nothing is accepted | `authz/routes.go:87-141`, `web/auth_test.go:591-594` | Before E04's first change route |
| F12 | A change request with no session signs in before the CSRF check refuses it | [Deferred work](../../deferred-work.md) | Before E04's first change route |
| F13 | The files listener does not filter identity headers | [Deferred work](../../deferred-work.md) | Before E02 audits a files request |
| F14 | No cap on sessions per account: 20,000 requests without a cookie made 20,000 sessions and audit entries. No cap on searches at once | Reproduced; `session.go:79-91`, `search.go:28-41` | Before a wider release |
| F15 | If the clock is set back, the 12-hour limit grows by that much. This came from the fix for host sleep | Reproduced; `session.go:72` | With F14 |
| F16 | CI never runs the race detector. A manual run found no races | `ci.yml` | With F5 |
| F17 | A matching link whose target cannot be read is left out of a search with no notice | Reproduced; `search.go:98-103` | With F1 |
| F18 | Lint does not catch `parser.ParseFile` or `http.ListenAndServeTLS`, which open files by name. The source import check can be fooled by a block comment, though `depguard` still catches the import | Read; reproduced | Next gate change |
| F19 | Names made of spaces, or with text-direction characters, can mislead in a listing | Reproduced in HTML only | E02's detailed view |

### Accept as is

- **Shared user:** Shelf and `tailscaled` run as the same user. It waits for the E01-REQ-57 finding.
- **Refusals can push out old audit entries.** Documented, and stdout keeps a copy.
- **Unlikely triggers:** an audit file replaced by a FIFO, and `tailscale up` succeeding while signed out, which was shown only with a stub.
- **Repeated `ok` and `fail` helpers** in eight CI scripts. Each script stands alone on purpose.

### Aggregate views

- **Architecture:** clean. Imports run one way with no cycles, and match the spine's module diagram. The one unplanned module is `reqlog`, which plan 1.5 explains.
- **Size:** no god class. About 4,100 lines of production Go and 6,300 of tests. The largest file is `config.go` at 463 lines, and the longest functions are `run` (107) and `validate` (105). `run` is the one to watch, since every story adds wiring to it.
- **Duplication:** the only costly case is two ways of doing one job in `fsroot`: reading a directory (F1) and finding overlaps (F8).
- **Conventions:** consistent error handling, comments and tests across all sessions.

### What worked

- Of the 17 threat rows that E01 owns, all have a test or script. Removing the main control failed a test wherever it was tried, except for the weak spots in F5.
- Checking the real Tailscale behavior in 1.7 found that a tailnet device could have forged a login. The listener moved before the first install.
- The extra security review of the CI gates found 16 items to close or decide, after the normal review had passed.

## Behavior verification

On 2026-12-28, a release build of `69cb8fb` from a clean clone was run on the author's Unraid server, in the development container.

- **Gates:** vet, tests, lint and `govulncheck` were clean. The release-build, stand-in exclusion, audit-lock, init and local dev-stack scripts all passed. The Landlock script passed for a kernel without Landlock.
- **Speed and size:** ready in 32 ms, a 1,000-file folder in 31 ms, and 15 MB of memory after light use.
- **Access:** hidden and missing folders both gave 404. An unlisted login, no login, and an untrusted peer all got 403, each with one audit entry.
- **Paths and links:** `..`, a backslash, and a link to `/etc` all gave 404. Markup in a file name showed as text.
- **Search:** found a nested name in another case, and stopped at 500 results with a notice.
- **Sessions:** a second request reused the session. Another login with that cookie got its own session, and the old one ended. A cookie value chosen by the client was replaced. No session ID was in the log.
- **Problem found:** F1, through repeated test runs.

**On the installed container, by the author** (Notes of stories 1.7 to 1.9): sign-in on a phone, both ports, refusal of an unlisted login, both side-door checks, the hardening settings, a listing of 3,181 folders in 104 ms, and a search of about 111,000 entries in 1.4 s.

**Never checked on the server:** stopping either process (E01-REQ-34; CI does it), and Unraid's own Tailscale (E01-REQ-57).

## Previous-retro follow-through

Nothing to follow through on. This is the initiative's first epic, so no previous retrospective file exists.

## Action items

All are proposals. None has been applied.

| # | Action | Kind | Owner |
|---|---|---|---|
| A1 | Make `List` survive one bad entry, take the request's context, and have limits. Count unreadable link targets in search (F1, F17) | Code | Amelia (dev) |
| A2 | Refuse a `trusted_proxies` list without `127.0.0.1`, and logins that can never match. Warn if Shelf's user can write the config directory (F2, F7) | Code | Amelia |
| A3 | Use mount sources in the private-folder check, and log both nested-folder warnings (F8, F9) | Code | Amelia |
| A4 | Add the missing tests from F5, and a race-detector step in CI (F16) | Tests | Amelia |
| A5 | Push `edge` only from the tip of `main`, give each `main` commit its own run, and publish the image that was tested (F4, F6) | CI | Amelia |
| A6 | Tie the Go versions together, require checksums for downloads and vendored files, and scan `tailscaled` on a schedule (F6) | CI | Amelia |
| A7 | Give the GitHub App read access to Actions, and require the `gates` check on `main` (F3) | Setting | Zach |
| A8 | Find the intermittent CI test, once its log can be read (F3) | Investigation | Amelia |
| A9 | After each merge, wait for the `main` run and report a failure (F3) | Process | The merging agent |
| A10 | Update the epic, story 1.7, the threat model, the spine, `ci-gates.md` and `config.md` (F10) | Spec reconciliation | Sofia (PO) for tickets, Winston (architect) for the spine and threat model, Amelia for `docs/` |
| A11 | Put F11 and F12 into E04, and F13 and the vendored-file rule into E02, when those epics are refined | Planning | Sofia |
| A12 | Run the E01-REQ-57 check, and time an install in E05 (OKR-2). Both were waived for this epic only | Check | Zach |

**Process lessons**

- **All 12 builds used the `quick` review, although 8 of the tickets are high risk.** The deeper passes found much more: 16 gate items after 1.10, and F1 to F9 here. For high-risk tickets, use more lenses before the merge, above all where two tickets meet.
- **Reviews rejected faults as unlikely without trying them on Unraid's filesystem.** F1 is the example. Run filesystem tests with `TMPDIR` on `/data`, as plan 1.12 did for the audit log.
- **Docker checks first ran in CI, and server checks fell to the author.** The first Docker run found a bug, and publishing needed a follow-up pull request. The author asked twice why the agent could not do these checks itself. Decide before E02 whether to give it a way to.
- **The first install plan did not fit Unraid.** It had the author build with Docker by hand, and they had to ask for a template and a registry image. Check how the platform is normally used before planning an install.
- **The author had to ask for automatic merging several times.** It is now a written rule.

## Decision records

One decision passes the test. The author approved it on 2026-12-28, and it is written in [adr-listen-on-127-0-0-2-trust-only-127-0-0-1.md](../../adr-listen-on-127-0-0-2-trust-only-127-0-0-1.md):

- **Shelf listens on `127.0.0.2` but trusts only `127.0.0.1`.** Plan 1.7, commit `57835b6`, INV-10, threat S1. It looks like a mistake without its reason: `tailscaled` forwards unhandled tailnet ports to `127.0.0.1`, so listening there would allow a forged login. The spine's AD-2 and a comment in `run.go` mention it, but no ADR did.

Other plan decisions are already in an ADR or are easy to reverse.

## Acceptance verdict

**Accepted with open items**, on declared criteria. The machine verdict was **rejected**, because one `Done when` item is not met. On 2026-12-28 the author overrode it, and waived the install time and E01-REQ-57 for this epic. The open items are A1 to A12 and F11 to F19.

| `Done when` | Result | Evidence |
|---|---|---|
| Unlisted account refused, listed one sees only its folders, on the server | Met | Story 1.7 Notes. The refusal was tested by taking the author's own login out of the config |
| 1,000 files list within 2 s on the server | Met | 104 ms for 3,181 folders on the installed container; 31 ms for 1,000 files here |
| Negative tests for the 17 threat rows run on every build and pass | Met, with a weak D2 test (F5) | Mutation results above; CI on `69cb8fb` |
| Route audit and lint, dependency and vulnerability gates pass | Met | CI on `69cb8fb`, all jobs green |
| Five ADRs accepted | Met | Each ADR's Status section |
| Image within limits, and an interim install time recorded | **Not met** | The limits are met, with the size limit as amended to 150 MB. **The install was not timed** (story 1.7 Notes, E01-REQ-41) |

E01-REQ-57 is also open: the author deferred it on 2026-12-28.

Neither gap is a fault in the product. The first install cannot be timed again, and E05 already plans a timed run. F1 is a real bug, but rare, and the page works on reload, so it does not block acceptance.

## Open questions

1. Which test failed on `main` on 2026-12-27?
2. Should the agent get a way to run Docker and server checks?
