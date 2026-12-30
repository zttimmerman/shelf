---
title: 'Play and seek video and audio'
type: feature
ticket: '2'
created: '2026-12-30'
status: built
baseline_revision: 'f4bd4120bed8e04aa532f4c8838d2e98bb6fcb33'
route: full
route_source: auto
risk: high
review: thorough
review_source: pinned
lenses_ran: [blind-hunter, edge-case-hunter, verification-gap, intent-alignment, security]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-play-and-seek-video-and-audio.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/viewing-links.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E02-REQ-07, E02-REQ-24, E02-REQ-25, E02-REQ-26, E02-REQ-27, E02-REQ-28, E02-REQ-29, E02-REQ-30, E02-REQ-31; OKR-3, OKR-4; INV-03, INV-05, INV-08

**Problem:** Video and audio show "Shelf cannot show this type". The files port sends only whole files and cuts every response off at 60 s, so a film could neither seek nor finish.

**Approach:** Show the browser's own player, answer byte ranges, and let a file response last as long as the client keeps taking data and its session is active.

## Boundaries & Constraints

**Always:**
- INV-03: every range request needs a valid viewing link, checked as today.
- INV-05: 200, 206 and 416 all carry the files headers, `Cache-Control: no-store` included. Types come only from the type table.
- INV-08: the server enforces the session limits during a response. Playback extends the idle limit, never the 12 hours.
- The app listener keeps its fixed 60 s write limit, and the files listener starts each response with the same one.
- No part of a link reaches a log line (INV-14). No new dependency (INV-15).

**Never:**
- `http.ServeContent`: it guesses types and drops `Cache-Control` on a 416.
- A player library, MKV or video thumbnails (E03), thumbnails (2.3), next and previous (2.4), text (2.5), a download button (E04).
- A cap on streams per account (accepted for v1).
- Remembering the playing position.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E02-REQ-24 | Player | Each video and audio extension | `<video>` or `<audio>` with controls, playing inline, from the files port; no script but `shelf.js` | — |
| E02-REQ-07 | Cannot play | Text saved as `.mp4`; also when it fails before the script runs | The page says the browser cannot play it, and that a reload may help | — |
| E02-REQ-25 | Range | First, middle, open-ended, last N bytes, end past the file | 206, exactly those bytes, `Content-Range` | — |
| E02-REQ-25 | Bad range | Start at or past the end, last 0 bytes, any range of an empty file | 416, `Content-Range: bytes */size`, all files headers | — |
| E02-REQ-25 | Range to ignore | Malformed, another unit, several ranges, `If-Range`, HEAD | 200 for the whole file | — |
| E02-REQ-25 | Unreadable at the offset | First read fails | The same 404 | Cause logged, no path |
| E02-REQ-25 | Bytes in the log | Whole, range, HEAD, early leaver, app page | `bytes` on every request line; 0 for HEAD | — |
| E02-REQ-26 (D2) | Slow, steady client | Reads past the write limit | The whole file arrives | — |
| E02-REQ-27 (D2) | Stuck client | Accepts nothing for the limit | Connection closed, file closed, no goroutine left | — |
| E02-REQ-28 | Long play | One response over 3 simulated hours | Session still active | — |
| E02-REQ-29 | Session ends mid-response | 12 h pass, or the session ends | Response stops within a simulated minute, connection closed | — |

</frozen-after-approval>

## Code Map

- `internal/content/content.go` -- `file` holds the send loop: 64 KB buffer, first read before the headers so a fault still gets the 404, `Content-Length`, `ErrAbortHandler` on a late fault. `setHeaders`, `notFound`, `disposition` stay.
- `internal/fsroot/file.go` -- `Contents` is an `io.ReadCloser` with `Size`; `pathless` strips paths from errors. Needs a seek. `internal/web/view.go` opens and closes one too.
- `internal/viewlink/viewlink.go` -- `Verify` returns `Target{Folder, Path}` and counts activity once. Tests compare `Target` with `==`.
- `internal/session/session.go` -- `Activity(link)` counts activity and reports whether the session is active. Reuse as is.
- `internal/reqlog/reqlog.go` -- `recorder` sees every `Write`; `Unwrap` lets `http.ResponseController` set deadlines.
- `internal/media/types.go`, `types_test.go` -- `Type.Picture bool`, and the table written out in the test.
- `internal/web/view.go`, `web/web.go` (`ViewData`), `web/templates/pages/view.html`, `web/static/shelf.{js,css}` -- the page. INV-06's `media-src` already allows the files origin.
- `cmd/shelf/run.go` -- limits, `newServers`, `newServer`. `TestServerLimits` pins the limits: do not change it.
- `cmd/shelf/browser_test.go` -- `site`, `browser`, `testBroken`, `setSlowScript`; it uses the servers' handlers only.
- `internal/content/content_test.go` -- `env` with a fake clock; `wantHeaders` compares the whole header set; `wantClosed`, `wantNoLink`.

## Tasks & Acceptance

**Execution:**

Tracer, end to end:
- [x] `internal/fsroot/file.go` -- make `Contents` seekable, with path-free errors -- ranges
- [x] `internal/content/range.go` (new) -- parse one byte range against a size -- small, and tested by itself
- [x] `internal/content/content.go` -- 200, 206 and 416 with `Accept-Ranges`, as in Design Notes
- [x] `internal/media/types.go` -- replace `Picture` with the way the view shows a type: none, picture, video or audio
- [x] `internal/web/view.go`, `web/web.go`, `view.html`, `shelf.js`, `shelf.css` -- the players and their message

Widen:
- [x] `internal/viewlink/viewlink.go` -- count activity again for a verified target, without checking the signature again
- [x] `internal/content/content.go` -- before each chunk, check the session and renew the write limit
- [x] `cmd/shelf/run.go` -- pass `writeTimeout` to `content`; 128 KB send buffer on files connections
- [x] `internal/reqlog/reqlog.go` -- `bytes` on every request line
- [x] Tests beside each package -- every matrix row; `FuzzRange` with its seeds in `go test`. The real files server delivers to a slow, steady client, so removing the send buffer fails a test
- [x] `cmd/shelf/browser_test.go`, `testdata/view/` -- broken `.mp4`, with and without the slow script; a small clip that plays with no message; a large WAV made at run time: seek near its end, and the bytes sent stay below its size
- [x] `deploy/ci/check-dev-stack.sh` -- a range of the sample photo through the proxy gives 206 and those bytes
- [x] `docs/routes.md`, `docs/viewing-links.md`, `docs/ci-gates.md`, `threat-model.md` (D2 checks), architecture spine if it describes this

**Acceptance Criteria:**
- E02-REQ-24: The detailed view shall load no script but `/static/shelf.js`.
- E02-REQ-25: WHEN Chrome seeks near the end of a large file, Shelf shall send less than the whole file.
- E02-REQ-27: WHEN the stuck-client test ends, no handler shall be running and no file open.
- E02-REQ-30, OKR-3: WHEN the image is published, the author shall record in the story's Notes which JPEG, PNG and MP4 test files open and seek on their iPhone and Mac.
- E02-REQ-31, OKR-4: WHEN the author plays a test MP4 over Tailscale, the first frame shall show within 5 s; the author records the time.
- INV-15: `go.mod`, `pins.txt` and `.golangci.yml` shall be unchanged.

## Implementation Notes

- **htmx:** the base template put htmx on every page, so the detailed view did not meet E02-REQ-24's "no script but `shelf.js`". The view page now leaves it out, and `web/web_test.go` holds each page to its exact scripts. Nothing on the page used it.
- **Test files:** lint bans package `os`'s calls in `cmd/shelf`, so the large WAV and the slow client's file are made in memory, behind the folder interface. `newServers` therefore takes `web.Folders`, not `*fsroot.Roots`.
- **Browser clip:** `clip.webm` (1.6 KB, VP8) comes from Chrome's `MediaRecorder`. MP4 playback itself is only checked by the author, on the devices.
- **Seek, Chrome 159:** a seek near the end of a 212 MB WAV sent 6.1 MB, in 2 ranges.
- **Send buffer:** with it, `TestSlowClient` passes at a write limit of 200 ms; without it, it fails even at 1.3 s. The test uses 600 ms.

**After review, 2026-12-30:** the log says when Shelf stops a response, because the session ended or the client was too slow. `TestServerLimits` covers the files server, `TestSlowClient` outlasts the server's own timeouts, the message is tested for audio, and CI fuzzes `FuzzRange`. All checks in Verification passed again on the final code.

## Plan Change Log

## Review Triage Log

### Pass 1, 2026-12-30 (thorough, plus a security lens)

Findings: 0 high, 5 medium, 16 low, 3 false, 2 maybe-false. No intent_gap or bad_plan.

| # | Lens | Finding | Verdict | Route | Evidence |
|---|---|---|---|---|---|
| 1 | blind, verification | `FuzzRange` runs in CI with its seeds only | medium | patch | `ci.yml` fuzzes `FuzzList` and `FuzzVerify`; a `Range` header is untrusted input too |
| 2 | verification | No test holds the files server to the 60 s write limit and the other limits | medium | patch | `TestServerLimits` builds only the app's server, and `newFilesServer` changes its own |
| 3 | verification | No test has a response outlast the server's read and write timeouts | medium | patch | `TestSlowClient` shortens only `WriteLimit`. The mechanism the finding gives is wrong: `net/http` clears the read deadline (security review, and an experiment) |
| 4 | verification | The message is never shown for audio in the browser test | medium | patch | `testBrokenVideo` opens only a video |
| 5 | blind | The log does not say why a response stopped early | medium | patch | An ended session, a stuck client and a client that left all give the same line. The author's device checks need to tell them apart |
| 6 | blind, edge, intent | The limit is per write, so a client under about 1 to 3 KB/s is cut off though it takes data; the docs say "takes nothing" | low | patch the docs | Measured: 19 s at 8 KB/s. No media is that slow |
| 7 | blind | `docs/ci-gates.md` says the song plays after the seek | low | patch | The test checks the position and that data is ready |
| 8 | blind, intent | `docs/ci-gates.md` does not say that no MP4 is played | low | patch | Read there |
| 9 | blind | The docs do not say what a pause of over an hour does | low | patch | One sentence |
| 10 | blind | The threat model's table still says it holds E01's rows only | low | patch | Read there |
| 11 | blind | A comment line in `check-browser.sh` is too long | low | patch | Read there |
| 12 | edge | Behind Tailscale Serve, the proxy's own buffers may hide a slow client's progress for over 60 s | maybe-false | defer | Needs the real Serve; the author's film of over an hour settles it |
| 13 | security | Whether a paused player goes on after Shelf closes the connection | maybe-false | defer, with 12 | In Chrome 159, a song paused for 75 s stayed ready with no error, but Chrome had closed the connection itself. Playback did not run in this container |
| 14 | blind | Errors from setting the deadline and the send buffer are dropped | low | reject | `TestSlowClient` fails on the real server without either |
| 15 | blind | A zero `WriteLimit` is accepted | low | reject | One caller, which sets it; every file test on the real server would fail |
| 16 | blind | 416 comes before the file is read, against "one 404" | false | reject | `docs/routes.md` names 416 first, and the 404 for everything else |
| 17 | blind | An interrupted download starts again from zero, for lack of a validator | low | reject | Shelf has no download yet; E04 owns it |
| 18 | blind, edge | A stop waits 5 s for a stream, and logs a warning | low | reject | As designed in E01: `stopTimeout`, then `Close`. The warning is true |
| 19 | blind | A running stream is not in the log until it ends | low | reject | No cap on streams is an accepted risk for v1 |
| 20 | blind | The switch on the view has no default | low | reject | A new view without its case shows at once on its page |
| 21 | blind | The message stays if playback recovers | false | reject | An `error` event on a media element is final until it loads again |
| 22 | blind | Only a comment keeps `Target` out of the log | low | reject | `Session` has the same rule, and tests look for links in the log |
| 23 | security | `bytes` can hint at which file was opened | low | reject | INV-14 does not list sizes, and E02-REQ-25 asks for them |
| 24 | security | A disk read that hangs delays the session check | low | reject | No bytes go out meanwhile, and the check comes before the next write |
| 25 | security | The unit `bytes` also matches with a long s | low | reject | It gives an ordinary range |
| 26 | intent | Proof sits at handlers and synthetic files, not real devices and films | false | reject | Describes where tests sit; the intent gives E02-REQ-30 and 31 to the author |

## Design Notes

**Ranges.** Only GET, unit `bytes`, one range. Anything else that is malformed or not supported is ignored, as RFC 9110 allows. Shelf sends no validator, so an `If-Range` can never match and also means the whole file. A number too large for `int64` counts as past the end. Order: open, parse, seek, first read, headers.

**Each chunk.** Before every write: count activity, stop if the session has ended, set the write limit to 60 s from now. A write blocks for at most 60 s, so an ended session stops within a minute with no timer. To stop, return early: `net/http` closes a connection whose `Content-Length` was not met. Do not stop on `r.Context()`; the write error already covers a client that left.

**Send buffer (measured 2026-12-30).** A blocked write wakes only when about a third of the kernel's send buffer has drained, and Linux lets that buffer grow to megabytes. A steady client at 40 KB/s, about a 320 kbps MP3, then blocked one write for 65 s, so the 60 s rule would cut it off. With a 128 KB buffer the longest write was 4 s, and 19 s at 8 KB/s. Loopback speed fell only from 10.0 to 9.7 GB/s. It also keeps the logged bytes close to what the client took.

**Logged bytes** are those handed to the connection. A client that leaves may have received a little less.

**Player.** `controls`, `playsinline`, `preload="metadata"`. The script listens for `error` and also checks `el.error`, for a failure before it ran. It shows the message and leaves the player, so that a failure in mid-film does not hide it.

**Known limit.** If a browser plays a file's sound but not its picture, it reports no error, so the page says nothing.

## Verification

**Commands:**
- `go vet ./... && go test ./... && CGO_ENABLED=1 go test -race ./...` -- expected: pass
- `TMPDIR=/data/<temp dir> go test ./internal/fsroot ./internal/content` -- expected: pass on the Unraid share
- `go test -run '^$' -fuzz '^FuzzRange$' -fuzztime 30s ./internal/content` -- expected: no failure
- `golangci-lint run -c .golangci.yml ./... && deploy/ci/check-lint-gates.sh && govulncheck ./...` -- expected: pass
- `deploy/ci/check-dev-stack.sh --local` -- expected: all ok
- `deploy/ci/check-browser.sh` -- expected: pass. Here, run it with `CHROMEWEBDRIVER=/data/.tmp-shelf-chrome/chromedriver-linux64 SHELF_CHROME=/data/.tmp-shelf-chrome/chrome-linux64/chrome SHELF_CHROME_NO_SANDBOX=1`

Keep large temporary files under `/data`, outside the repository, and delete them: `/tmp` is small and shared. This machine has no Docker and no `ffmpeg`; Chrome's `MediaRecorder` can make the small clip.

**Manual checks (the author, after the merge):**
- iPhone and Mac: the test set opens; each MP4 seeks near its end, and starts within 5 s. Also a `.mov` from the iPhone.
- iPhone: the log's `bytes` for one seeking session add up to less than the file. If video does not seek, send `private, no-cache` for video instead.
- One film for over an hour, then a seek.
