---
title: 'Open a photo in the detailed view'
type: feature
ticket: '1'
created: '2026-12-29'
status: built
baseline_revision: '49aeb3ab421a16175436a5c74f7df950d5f3f076'
route: full
route_source: auto
risk: high
review: thorough
review_source: pinned
lenses_ran: [blind-hunter, edge-case-hunter, verification-gap, intent-alignment, security]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-open-a-photo-in-the-detailed-view.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E02-REQ-01, E02-REQ-02, E02-REQ-03, E02-REQ-04, E02-REQ-05, E02-REQ-06, E02-REQ-07, E02-REQ-08, E02-REQ-09, E02-REQ-10, E02-REQ-11, E02-REQ-12, E02-REQ-13, E02-REQ-14, E02-REQ-15, E02-REQ-16, E02-REQ-17, E02-REQ-18, E02-REQ-19, E02-REQ-20, E02-REQ-21, E02-REQ-22, E02-REQ-23; OKR-1; INV-01, INV-03, INV-04, INV-05, INV-06, INV-08, INV-10, INV-14, INV-15

**Problem:** Shelf lists files but cannot open one. The files listener has no routes, and nothing proves that a script in a user's file stays off.

**Approach:** Add `/view/{folder}/{path…}` on the app port, which mints a signed viewing link, and `GET /f/{link}` on the files port, which checks the link and sends the file with the content headers. Prove the headers in a real browser on every build.

## Boundaries & Constraints

**Always:**
- INV-01, INV-04: files open only through `internal/fsroot`, after `ValidPath`; opening never waits, and only a regular file inside the folder opens.
- INV-03, INV-10: a files route takes access from a viewing link only. The identity filter runs there with the same `trusted_proxies`.
- INV-05: every response of the files handler carries the review's headers. Type and disposition come only from the type table.
- INV-06: the app policy stays exactly as it is. Pages come from `web.RenderPage`.
- INV-08, INV-14: a link holds neither the session ID nor the CSRF token, and no part of a link reaches a log line.
- INV-15: no new dependency. The browser test uses the Chrome and chromedriver already on the CI runner.
- The signature is checked, in constant time, before any field is read.
- If the browser test shows a script running, or a form arriving with an `Origin` other than `null`: stop and return to the security review.

**Never:**
- Players, ranges, long responses (2.2); thumbnails, grid (2.3); next, previous, swipe (2.4); text frame, `frame-src` (2.5); download button or audit (E04).
- `http.ServeContent`, `mime.TypeByExtension` or content sniffing.
- A lint exclusion, or `os/exec` in Go tests.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E02-REQ-01, 03, 04, 05 | Photo | JPEG or SVG, from a sorted listing or a search | `/view/…` page, `<img>` from the files port, folder link in the same order | — |
| E02-REQ-02 (I1) | Refused page | Bad, missing, directory, FIFO, link leading out, folder not allowed | The same 404; no link minted | — |
| E02-REQ-06 | Type not shown | PDF, MKV, MP4, text, no extension | "Shelf cannot show this type"; no files-port address | — |
| E02-REQ-07 | Broken photo | Text saved as `.jpg` | The page says the browser cannot show it | — |
| E02-REQ-08 (I3) | Misleading name | U+202E, newline, outer spaces | A visible mark in listing, search and view; Hebrew and accents unchanged | — |
| E02-REQ-09 | Two loads | Same page twice | Two different links | — |
| E02-REQ-10, 11, 12 | Bad link | Changed, cut or added character; foreign key; line break; second spelling; over 8 KB; other purpose | 404 | — |
| E02-REQ-13, 15 | Session | Idle 1 h, 12 h total, replaced, restarted; or files requests past 61 min | 404; or still active, then ends 60 min after the last | — |
| E02-REQ-14, 22 (S1) | Misuse | POST; another file; cookie and login header without a link | 404. A valid link with another login's header: the file | — |
| E02-REQ-17 (T1, T2) | Signed bad path or special file | `..`, leading `/`, NUL, backslash, bad UTF-8, empty part; FIFO, socket, directory, swapped link | 404 at once; `fsroot` not called for a bad path | — |
| E02-REQ-18 (I2) | Type | Every table row, any case, HTML saved as `.jpg`, quotes or line break in a name | Exactly the table's type and disposition; no extra header | — |
| E02-REQ-19, 20 | Failure | Every refusal; unreadable file; panic | Byte-identical 404; 500 for the panic; all headers on each | Read fault: cause logged under the request ID, no path |
| E02-REQ-21 (S1) | Forged address | `X-Forwarded-For` from an untrusted peer | `identity.SourceIP` gives the peer | — |
| E02-REQ-23 (I2) | Hostile file | HTML or SVG with scripts: `<img>`, opened directly, inline with the real headers; a form to the app | No script runs; no form arrives, or its `Origin` is `null` | Build fails |

</frozen-after-approval>

## Code Map

- `internal/fsroot/fsroot.go` -- `at` finds a root and checks `ValidPath`; `listError` maps errors to `ErrNotFound` or a path-free fault; `placeOf`-style flags via `root.OpenFile`. Landlock already allows reading files (`readRights`). Leave `landlock_syscall.go` alone: it is hash-pinned.
- `internal/session/session.go` -- `Session`, `Create`, `touch`. `Activity(id)` was made for the files port but has only test callers.
- `internal/authz/routes.go` -- `NewFiles(Authorizer)` audits files routes and answers unmatched ones with `http.NotFound`. Reuse as is.
- `internal/content/content.go` -- empty files listener; its tests want 404 everywhere.
- `internal/identity/identity.go` -- `Filter` changes the request in place; it must wrap the registry, not copy the request, or `reqlog` loses the route.
- `internal/web/pages.go` -- `below` validates `{path}`; `a.page`, `a.fail`. `listing.go` -- `dirPath`, `orderOf`, `order.query`, `folderData`, `shown`. `search.go` -- `searchData`.
- `web/web.go`, `web/templates/pages/`, `web/static/shelf.{js,css}` -- page data types and assets; every page needs samples in `web/web_test.go`, every route a sample request in `internal/web/auth_test.go`.
- `cmd/shelf/run.go` -- wiring; `newServer(log, "files", nil, …)`. `TestFilesPortIsAlways404` and `TestLogsHoldNoSecrets` in `run_test.go`.
- `deploy/ci/check-dev-stack.sh`, `check-landlock.sh` -- match unlinked file names in listings (`<td>hello.txt</td>`), which now become links.
- `.github/workflows/ci.yml` -- `test` job. `deploy/ci/check-audit-lock.sh` shows the pattern: a script runs a Go test that `go test` skips, and fails unless it ran.

## Tasks & Acceptance

**Execution:**

Tracer, end to end:
- [x] `internal/fsroot/file.go` -- `Roots.Open(name, path)`: open with `O_NONBLOCK`, check on the open file that it is regular, else `ErrNotFound` (a socket's `ENXIO` too) -- one opener for both ports
- [x] `internal/session/session.go` -- random `Link` ID per session; `Activity` takes the link ID -- a link never names the session
- [x] `internal/viewlink/viewlink.go` -- `New`, `Mint`, `Verify` as in Design Notes -- sole owner of the format
- [x] `internal/media/types.go` -- the type table: media type, disposition, and whether the view shows a picture -- shared by both listeners, which may not import each other
- [x] `internal/content/content.go` -- `GET /f/{link}`, link authorizer, headers around everything, identity filter, files error answer
- [x] `internal/web/view.go`, `web.go`, `web/web.go`, `web/templates/pages/view.html` -- the view route and page
- [x] `cmd/shelf/run.go` -- one session store and one `viewlink` for both listeners

Widen:
- [x] `internal/web/listing.go`, `search.go` -- link files; mark names, per path element, in names, headings and locations. The search box keeps the query as typed
- [x] `web/static/shelf.js`, `shelf.css` -- broken-photo message, also when the image failed before the script ran; picture fits the page
- [x] Unit tests beside each package -- every matrix row, a header test over the whole registry and type table, log capture, `FuzzVerify`
- [x] `cmd/shelf/browser_test.go` -- WebDriver over plain HTTP with the standard library; skipped unless the script runs it. Each no-script check has a control without the headers, which must run the script
- [x] `deploy/ci/check-browser.sh`, `.github/workflows/ci.yml` -- start chromedriver, run the test, fail unless it ran; add it and 30 s of `FuzzVerify` to the `test` job
- [x] `deploy/ci/check-dev-stack.sh`, `check-landlock.sh` -- expect file links; open the sample photo from the listing and a search, fetch its bytes, refuse an altered link
- [x] `docs/viewing-links.md` (new), `docs/routes.md`, `docs/ci-gates.md`, `docs/dev-stack.md`, architecture spine (contract index, `content` → `identity`), `deferred-work.md` (F13 closed)

**Acceptance Criteria:**
- E02-REQ-01, E02-REQ-05: WHEN the dev-stack check opens the sample photo from the listing and from a search, the page shall load it and link back in the same order.
- E02-REQ-10: WHEN Shelf restarts, every earlier link shall get 404.
- E02-REQ-16: WHEN every files route and failure has run, no log line, the server error log included, shall hold any part of a link.
- E02-REQ-23: WHEN CI runs, the browser test shall run in Chrome, and its absence shall fail the build.
- E02-REQ-23 (review B3): WHEN an SVG with its own styles loads in an `<img>`, it shall draw; Implementation Notes shall record whether its styles survive.
- INV-06: IF an app page loads an image from another origin or a script from the files port, THEN the browser shall refuse it.
- INV-15: `go.mod`, `pins.txt` and `.golangci.yml` shall be unchanged.
- Link contract: `docs/viewing-links.md` shall give the format, checks and lifetime.

## Implementation Notes

- **SVG styles (review B3):** in Chrome 159, an SVG sent as `attachment` with the files policy draws in an `<img>`, and keeps both its `<style>` element and its `style` attributes. Only Chrome was tested.
- **Scripts and forms (review A4):** no script ran in any case, and no form arrived from the page with the files headers. Each control ran every script and sent the form. With the policy taken out by hand, the test failed as it should.
- **Error answers** carry `Content-Disposition: inline` and plain text, so every response has all the INV-05 headers and a 404 can still be read in a browser.
- **`/mnt/user`:** a file replaced between the open and the check gives `ESTALE` or `ENOENT` there. `fsroot.Open` answers `ErrNotFound`.
- **Wiring:** `newServers` in `run.go` builds both servers, so the browser test uses the same ones as Shelf.
- **Browser check settings:** `SHELF_CHROME` and `SHELF_CHROME_NO_SANDBOX` let `check-browser.sh` run in a container. CI uses neither.

**After review, 2026-12-29:** `Open` now looks at the type before it opens, because opening a FIFO released a process that waited to write to it. The hostile files' scripts each report by themselves, and an SVG's scripts change its pixels, so one that ran inside an `<img>` would show. HTML named `.jpg` is opened too. All checks in Verification passed again on the final code, with Chrome 159.

## Plan Change Log

## Review Triage Log

### Pass 1, 2026-12-29 (thorough, plus a security lens)

Findings: 0 high, 11 medium, 14 low, 2 false, 0 maybe-false. No intent_gap or bad_plan.

| # | Lens | Finding | Verdict | Route | Evidence |
|---|---|---|---|---|---|
| 1 | security | Opening a FIFO releases a waiting writer, which then gets EPIPE; devices are opened too | medium | patch | Reproduced with a small script: the writer was released and got "Broken pipe" |
| 2 | edge | A directory or FIFO that Shelf may not open gives 500, not 404 | medium | patch, with 1 | `listError` passes EACCES on as a fault; E02-REQ-02 wants 404 for anything but a regular file |
| 3 | blind | Device nodes are opened before they are refused | medium | patch, with 1 | Same order in `Open` |
| 4 | security | The `<img>` check of `hostile.svg` cannot notice a script | medium | patch | An image document has its own title, cannot navigate the page and loads nothing |
| 5 | security | Every handler in the hostile files needs `ran` from the first `<script>` | medium | patch | Read in both files; `srcdoc` also needs same-origin access to its parent |
| 6 | security | No hostile contents opened under a type that is sent inline | medium | patch | `testScripts` uses only the two attachment types |
| 7 | blind | No HTML in an `<img>`, though `docs/ci-gates.md` says so | medium | patch, with 6 | The story's row asks for both types in an `<img>` |
| 8 | verification | No test looks for the link in a fault's log line | medium | patch | `TestFaultIsLogged` looks for the plain name, which a link holds only encoded |
| 9 | verification | No test notices a file left open by the files listener | medium | patch | `contents` uses `io.NopCloser` |
| 10 | verification | No test has a misleading configured folder name | medium | patch | `cleanText` accepts U+202E, and the test config has no such folder |
| 11 | edge | A file that needs over 60 s is cut off | low | reject | Real, and set by the intent: long responses are story 2.2 |
| 12 | blind | A cut response is logged as an ordinary 200 | low | reject | `duration_ms` shows the 60 s; story 2.2 rewrites this path |
| 13 | blind | `docs/routes.md` says "always sent whole" and not the 60 s limit | low | patch | Read there |
| 14 | blind | `threat-model.md`, row S1, still says the filter is missing | low | patch | Read there |
| 15 | edge, blind | Zero-width characters and U+2028/2029 are not marked | low | defer; narrow the claims | E02-REQ-08 names control and direction characters and outer spaces only. E01's listings had this too |
| 16 | edge, blind | Runs of spaces inside a name collapse | low | defer, with 15 | Same |
| 17 | blind | A download keeps the misleading name | low | defer | No page links to an attachment but an SVG, which ends in `.svg`. It matters with E04's download |
| 18 | blind | The broken-photo text blames the browser, also when the link has ended | low | patch | Any load error gives the same event |
| 19 | blind | The broken-photo text is not announced | low | patch | One attribute |
| 20 | edge | A write lease makes the open fail with EAGAIN | low | reject | Needs another program that holds a lease; a reload works; the fix is a retry loop |
| 21 | edge, blind | ESTALE from the open itself or from a read counts as a fault | low | reject | Only seen from `Stat`, which is handled. The kernel retries an open; a read gives the 404 and a log line |
| 22 | blind | A file that shrinks while it is sent is logged as ERROR | low | reject | Rare, and the line says exactly what happened |
| 23 | blind | `TestForgedAddress` skips the underscore spelling from a trusted proxy | low | reject | A trusted proxy never sends it, and the filter has its own tests |
| 24 | blind, verification | A stray comma ends a comment in `search.go` | low | patch | Read there |
| 25 | intent | The log test does not cover every failure in one capture | medium | patch, with 8 | Same gap |
| 26 | intent | Two `#nosec G115` notes are lint exclusions | false | reject | `.golangci.yml` requires such notes to name a rule and a reason, and the repository already uses them; no exclusion was added |
| 27 | intent | Some rows are proven below the real listener, or with curl | false | reject | Describes where tests sit. `TestBrowser` and `TestFilesPortWithoutLink` use the real wiring, and each row has a test that ran |

## Design Notes

**Link.** `base64url(fields || HMAC-SHA256(key, fields))`, unpadded, at most 8,192 characters. Integers are big-endian:

```text
version    1 byte, 1
purpose    uint16 length, "view"
link ID    uint16 length, bytes
issued     int64, Unix nanoseconds (so two loads never share a link)
folder     uint16 length, bytes
path       uint16 length, bytes
```

`Verify` order: length, decode, re-encode and compare, MAC, fields (no bytes left over), purpose, session activity. `content` then runs `ValidPath`. A percent-encoded spelling of a good link is refused too. A path too long for a link fails the page with a logged 500.

**Sending bytes.** No range support yet: 200, `Content-Length` and a copy. The first read comes before the headers, so a file that cannot be read still gets the 404. A later fault cuts the connection. The existing 60 s write limit stays until story 2.

**Unreadable file on the app page:** 500 with the cause logged, as for a listing. The files port answers 404 (E02-REQ-20).

**Name marks.** One mark, `�`, for each control or direction character and invalid byte; `␣` for each outer space.

**Browser test.** App and files handlers run on TLS test servers, with the real wiring, headers and `localhost`. A script that runs sets the title and moves the page to a beacon address; both are checked.

## Verification

**Commands:**
- `go vet ./... && go test ./... && CGO_ENABLED=1 go test -race ./...` -- expected: pass
- `TMPDIR=/data/<temp dir> go test ./internal/fsroot ./internal/content` -- expected: pass on the Unraid share
- `go test -run '^$' -fuzz '^FuzzVerify$' -fuzztime 30s ./internal/viewlink` -- expected: no failure
- `golangci-lint run -c .golangci.yml ./... && deploy/ci/check-lint-gates.sh` -- expected: pass
- `deploy/ci/check-dev-stack.sh --local` -- expected: all ok
- `deploy/ci/check-browser.sh` -- expected: pass in CI; locally only if a Chrome is available
