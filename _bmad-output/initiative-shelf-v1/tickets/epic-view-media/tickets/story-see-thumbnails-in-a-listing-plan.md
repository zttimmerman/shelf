---
title: 'See thumbnails in a listing'
type: feature
ticket: '3'
created: '2026-12-30'
status: built
baseline_revision: 'a2f3c483b56c14c72ca3de17fcfce0a065704b45'
route: full
route_source: auto
risk: high
review: thorough
review_source: pinned
lenses_ran: [blind-hunter, edge-case-hunter, verification-gap, intent-alignment, security]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-see-thumbnails-in-a-listing.md
  - _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/viewing-links.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E02-REQ-32, E02-REQ-33, E02-REQ-34, E02-REQ-35, E02-REQ-36, E02-REQ-37, E02-REQ-38, E02-REQ-39, E02-REQ-40, E02-REQ-41, E02-REQ-42, E02-REQ-43, E02-REQ-44, E02-REQ-45; OKR-1; INV-01, INV-03, INV-05, INV-07, INV-15

**Problem:** A listing shows only names, so finding a photo means opening files one by one.

**Approach:** Show thumbnails of JPEG, PNG and GIF files, as rows or a grid, and a placeholder for everything else. The files port makes each one on request, under the ADR's limits, and keeps it in a capped cache.

## Boundaries & Constraints

**Always:**
- INV-01: `state` gets the cache key as 32 bytes. No path or name reaches it.
- INV-03: each thumbnail has its own viewing link. Shelf verifies the link and opens the file before it looks in the cache.
- INV-05: every answer of the thumbnail route has the files headers, `no-store` included.
- INV-07: a cache entry changes nothing a user sees.
- INV-15: standard library only.
- Building a listing opens no file. 1,000 files still list within 2 s (OKR-5).
- No path, name or part of a link in a log line (INV-14).

**Never:**
- Thumbnails of WebP, HEIC or video, or another decoder (E03, new ADR).
- Thumbnails in search results. Next, previous and swipe (2.4). Text (2.5).
- Remembering rows or grid anywhere but in the address.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E02-REQ-32, 33 | Mixed folder | JPEG, PNG, GIF, WebP, MP4, PDF, subfolder | Three thumbnails; a placeholder for each other kind; each leads where the name does | — |
| E02-REQ-33 | Thumbnail fails | Damaged JPEG | Placeholder in the browser | — |
| E02-REQ-34 | Grid | `?view=grid`, then sort, subfolder, Up, detailed view, back | Grid throughout, same entries, order and notices; a missing or unknown value is rows | — |
| E02-REQ-35 | Long folder | 500 photos, not scrolled | Requests only near the screen | — |
| E02-REQ-36 | Orientation | Each of the eight Exif values; a location | Upright, at most 512 px, never enlarged, no metadata | A bad value counts as upright |
| E02-REQ-36 | No thumbnail | PDF, WebP, renamed text file, refused or failed image | The same 404 | — |
| E02-REQ-37 (D5) | Too big | 65,535 × 65,535 header; crafted progressive JPEG; over 100 MB | Refused, no image allocated | Remembered |
| E02-REQ-37 (D5) | Several large images in a row | Each just under the limit | Peak memory stays that of one | — |
| E02-REQ-38 (D5) | Time or client | Endless reader; client leaves while decoding or waiting | Stops at the next read; the next one starts | Time is remembered, leaving is not |
| E02-REQ-39 | Several at once | One waits past the write limit | One decode at a time; all arrive | — |
| E02-REQ-39, 45 | Session ends while waiting | — | The same 404 | — |
| E02-REQ-40 | Panic | Decoder made to panic | 404; the next request works | Logged, remembered |
| E02-REQ-41 | Asked again | Failed file twice, then changed; disk read error | One decode, then another; an error is not remembered | Cause logged |
| E02-REQ-42 | Key | Fields shifted between folder and path; file changed in place | Different keys | — |
| E02-REQ-42 | Torn entry | Truncated or altered cache file | Counts as absent, made again | — |
| E02-REQ-43 | Cap | Thumbnails, then only failures, past a small cap; also after a restart | Oldest go first; total under the cap; each counts at least 4 kB | — |
| E02-REQ-44 | Cannot write | Full disk; no state directory | Thumbnail served | One log line, no path |
| E02-REQ-45 (I1) | Cached, then no access | Altered link, ended session, unreadable file, file swapped for a link leading out; account without the folder | 404 for each; no link to it on any page | — |

</frozen-after-approval>

## Code Map

- `internal/content/content.go` -- `Routes`, `authorize` (already cuts the link at the next `/`), `setHeaders`, `notFound`, `fault`. `file` stays as it is.
- `internal/fsroot/file.go` -- `Contents{ReadSeekCloser, Size}`; needs `ModTime` from the same `Stat` on the open file.
- `internal/viewlink/viewlink.go` -- `Mint`, `Verify`, `Activity`. Reuse as is.
- `internal/media/types.go` -- the type table; the test writes the table out.
- `internal/state/audit.go` -- the pattern for Shelf's own files: `os.OpenRoot` on the state directory, which `state` never creates; mode 0700; retries after a failed start. Do not change it.
- `internal/web/listing.go` -- `order`, `query()`, `folderData`; every link that must keep the choice is built here or in `view.go`.
- `web/web.go` (`FolderData`, `Entry`), `folder.html`, `web/static/shelf.{js,css}`. The CSP's `img-src` already allows the files origin.
- `cmd/shelf/run.go` -- `newServers`, `at.state`; `newFilesServer` sets the 60 s write timeout, which a waiting request outlives.
- `internal/fsroot/landlock.go` -- the state directory already gets the write rights needed.
- Go 1.27.5 `image/jpeg`: 4:2:0 to 4:4:4 planes, "flex" sampling as 4:4:4, a fourth plane plus 4 bytes a pixel for CMYK, 4 bytes a pixel more for RGB JPEGs, and 4 bytes a sample for progressive coefficients.

## Tasks & Acceptance

**Execution:**

Tracer, end to end:
- [x] `internal/fsroot/file.go` -- add `ModTime`
- [x] `internal/media/types.go` -- mark the types that have a thumbnail, and each type's kind of placeholder
- [x] `internal/media/thumb.go` (new) -- header, estimate, decode, turn, resize, encode
- [x] `internal/content/thumb.go` (new) -- `GET /f/{link}/thumb`
- [x] `internal/web/listing.go`, `web/web.go`, `folder.html`, `shelf.css`, `shelf.js` -- thumbnails and placeholders in rows

Widen:
- [x] `internal/media/thumb.go` -- every limit, panic recovery, freeing memory
- [x] `internal/state/thumbs.go` (new) -- the cache: get, put, index, cap, temporary files
- [x] `internal/content/thumb.go` -- key, slot, remembered failures, session check after a wait
- [x] `cmd/shelf/run.go` -- wire the cache
- [x] `internal/web/listing.go`, `view.go`, templates, CSS -- grid, and the choice in every link
- [x] Tests beside each package -- every matrix row; fuzz tests for the header parser and the estimate, 30 s each in `ci.yml`
- [x] `cmd/shelf/browser_test.go` -- thumbnails, placeholders, damaged JPEG, 500 photos, grid
- [x] `deploy/ci/check-dev-stack.sh` -- the sample photo's thumbnail through the proxy
- [x] `docs/routes.md`, `docs/viewing-links.md`, `docs/config.md`, `docs/dev-stack.md`, `docs/install.md` (backups), `docs/ci-gates.md`, `threat-model.md` (D5, I1 checks), architecture spine

**Acceptance Criteria:**
- E02-REQ-32: WHEN a folder of 1,000 photos is listed, Shelf shall open no file and answer within 2 s.
- E02-REQ-37: For normal, progressive and 16-bit files, the estimate shall not be below the memory measured.
- E02-REQ-37: WHEN the ADR's crafted files run against the release build, the story's Notes shall record its peak memory, about 200 MB at most.
- INV-15: `go.mod`, `pins.txt` and `.golangci.yml` shall be unchanged.

## Implementation Notes

- **Format from the contents.** The extension decides whether a file can have a thumbnail; its first bytes decide which decoder reads it. So a JPEG called `.png` has one.
- **What the log calls a failure** is INFO (`file has no thumbnail`), because an honest large file is one too. Only a decoder's panic is an ERROR.
- **Memory is given back** only after a decode whose estimate is over 8 MB. For smaller ones it would only cost time.
- **`view.go` did not change.** The choice travels in `order.query()`, which the detailed view already used.
- **A path too long for a link** gets a placeholder in the listing, where the detailed view answers 500.
- **Estimates against measurements.** `TestEstimate` compares the estimate with all that a decode allocates, which is never less than what it holds at once, for 32 JPEG, 37 PNG and 2 GIF variants. `FuzzEstimate` does the same for random files.
- **Peak memory** of the release build: 192 MB. Details are in the story's Notes.

**After review, 2026-12-30:** memory is given back after a decoder panic too; a 404 after a long wait arrives; the header read has a limit of 60 s; a timeout that was mostly the disk's is not remembered (E02-REQ-41, "disk errors pass"); the estimate counts every row buffer of an interlaced PNG. All checks in Verification passed again on the final code. The peak memory was not measured again: only that estimate changed, and it went up.

## Plan Change Log

## Review Triage Log

### Pass 1, 2026-12-30 (thorough, plus a security lens)

Findings: 0 high, 6 medium, 20 low, 0 false, 1 maybe-false. No intent_gap or bad_plan. The same finding from several lenses is one row.

| # | Lens | Finding | Verdict | Route | Evidence |
|---|---|---|---|---|---|
| 1 | blind, edge, security | A decoder panic skips the memory release | medium | patch | `make` sets `taken` only when it returns; the recover path leaves 0, so the next decode comes on top |
| 2 | blind | A failure after a wait of over 60 s cannot send its 404 | medium | patch | `thumb` renews the write limit only on the success path, after `notFound` |
| 3 | blind, edge, security | A slow disk makes a good photo a remembered failure | medium | patch | The 10 s include the reads. The limit stays; a timeout is remembered only if the decoder, not the disk, took most of it |
| 4 | blind, edge, security | The header read holds the slot with no time limit | medium | patch | `deadline` is zero until `readHeader` returns, and a header can be 100 MB. It gets a limit of its own, not remembered |
| 5 | verification | `TestEstimate` cannot see a missing byte a pixel | medium | patch | 1.9 MP images against 4 MB of overhead |
| 6 | verification | No test proves a cache hit, or an entry in `<state>/thumbs` | medium | patch | `TestThumbRealFiles` checks status and width only, which a new decode gives too |
| 7 | security | The estimate is too low for wide interlaced 16-bit PNGs | low | patch | `readImagePass` allocates two rows for each pass; at most about 60 MB over |
| 8 | verification, blind, intent | `TestThumbsFullDisk` (now `TestThumbsReadOnly`) never leaves a partial file, and its comment claims it | low | patch | A folder of mode 0500 stops the file from being made |
| 9 | blind | No color check for CMYK, YCCK and RGB JPEGs, though Shelf feeds the decoder its own header | low | patch | Read in `TestFormats` |
| 10 | blind | A Go upgrade leaves old refusals | low | patch the comment | `thumbFormat` names the limits and the output only |
| 11 | blind | `docs/install.md` does not give the new memory peak | low | patch | Read there |
| 12 | blind | The grid keeps a Type header for a column it hides | low | patch | Read in `shelf.css` |
| 13 | edge | The Size header can wrap before its sort arrow | low | patch | The old rule covered `th` |
| 14 | blind, security | A file replaced with the same size and time keeps its old thumbnail | low | patch the docs | The key is as E02-REQ-42 sets it |
| 15 | edge, intent | The docs say every link keeps the grid; Home and search do not | low | patch the docs | E02-REQ-34 lists neither, and search drops the order too |
| 16 | blind, edge, security | Waiting requests have no cap, and each holds an open file. One that declares a body is not noticed when it leaves | low | defer, and the threat model's D2 | Needs a signed-in account; the same class as the streams accepted for v1 |
| 17 | security | A read that hangs holds the slot | maybe-false | defer, with 16 | True of any hung disk read, as for listings. Whether it happens on the server is not known |
| 18 | blind, edge | A GIF whose first frame is smaller than its canvas is cropped | low | reject, in the docs | Rare for a first frame; the fix adds an image and its estimate |
| 19 | blind | A failed write at the cap still removes the oldest entry | low | reject | It only costs one decode |
| 20 | blind | A panic's log line has no stack | low | reject | The request ID leads to the file's request; no such panic is known |
| 21 | blind, edge | The first write after a start reads the whole folder under the lock | low | reject | Once per start; a normal cache is about 10,000 entries |
| 22 | blind | `Get` logs no read error | low | reject | Its own folder; a failed write is logged |
| 23 | edge | 10,000 photos in a path of several kB make a very large page | low | reject | No one has such a path |
| 24 | edge | A PNG's own Exif rotation is ignored | low | reject | A known limit in the approved plan |
| 25 | intent | A queued request whose session has ended still decodes | low | reject | It gets the 404, and the work is kept |
| 26 | blind | `display: grid` can remove a table's meaning for screen readers | low | reject | The narrow layout has done so since E01; names stay links in order |
| 27 | intent | Some tests join parts with stand-ins, and the release build's memory is measured by hand | low | reject | 6 joins the parts that matter; the plan asks for the measurement by hand |

## Design Notes

- **Memory between decodes.** Measured, Go 1.27.5: a 173 MB decode repeated peaks at 342 MB, because the first image is not yet collected. `debug.FreeOSMemory` after each large decode, before the slot is released, keeps it at 172 MB and takes about 6 ms.
- **The JPEG header cannot disagree with the decoder.** Shelf's parser reads up to the first scan, keeps only the segments the decoder needs, and feeds the decoder those bytes followed by the rest of the file. So the decoder sees exactly what was estimated. One gap is left: an Adobe marker after the first scan can switch on the RGB conversion (4 bytes a pixel). The reader refuses a file with one there.
- **The clock starts after the header is read**, which E02-REQ-38 allows ("a decode has run for 10 s"). A sleeping Unraid disk can take about 10 s to spin up on the first read, and good photos would otherwise be remembered as failed. The 100 MB limit bounds the header read.
- **Short overruns.** The reader gives the decoder at most 512 bytes at a time, so it checks the time often. The resize checks it too.
- **Errors.** The reader remembers why it stopped: disk error or client gone (not remembered), or time (remembered). Everything else the decoder reports is remembered.
- **Order in the route.** Verify, open, type, cache, wait for the slot, cache again, decode, store, free, release. Then check the session and set a new write limit before sending.
- **Cache entry.** One flat directory of files named by the key in hex. Each holds a kind (thumbnail or failure), the data and a CRC-32. After a power loss a file can be empty, so an empty file must not read as a failure. The index is built at the first write, oldest first by modified time, and leftover temporary files are removed then.
- **Listing.** Rows and grid share one table and differ only by a class. The placeholder sits under a lazy `<img>` of fixed size, and shows when the image fails. Transparent pixels become white.
- **Known limits.** Rotation is read from JPEG only. Colour profiles are dropped with the metadata, so wide-colour photos look slightly paler as thumbnails.

## Verification

**Commands:**
- `go vet ./... && go mod tidy -diff && go test ./...` -- expected: pass
- `CGO_ENABLED=1 go test -race ./...` -- expected: pass
- `TMPDIR=<dir on /data> go test ./internal/fsroot ./internal/content ./internal/state` -- expected: pass
- the two new fuzz tests, 30 s each -- expected: no failure
- `golangci-lint run`, `deploy/ci/check-lint-gates.sh`, `govulncheck ./...` -- expected: clean
- `deploy/ci/check-browser.sh`, `deploy/ci/check-dev-stack.sh --local` -- expected: pass

**Manual checks:**
- Peak memory of the release build with the crafted files, recorded in the story's Notes.
- After publishing, the author looks at a folder of photos as rows and grid, on the iPhone and the Mac.

**This machine:**
- `/` and `/tmp` are small and shared. Put large temporary files, and Chrome, in a new directory directly under `/data`, never in the repository, and delete it when done.
- Chrome for `check-browser.sh`: download `chrome-linux64.zip` and `chromedriver-linux64.zip` from `https://storage.googleapis.com/chrome-for-testing-public/159.0.8154.112/linux64/`, and set `CHROMEWEBDRIVER`, `SHELF_CHROME` and `SHELF_CHROME_NO_SANDBOX=1`.
- There is no Docker here, on purpose. CI runs the checks that need it. The enforced Landlock case cannot run here either.
