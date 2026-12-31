---
id: 3
type: story
title: "See thumbnails in a listing"
parent: epic-view-media
covers: [E02-REQ-32, E02-REQ-33, E02-REQ-34, E02-REQ-35, E02-REQ-36, E02-REQ-37, E02-REQ-38, E02-REQ-39, E02-REQ-40, E02-REQ-41, E02-REQ-42, E02-REQ-43, E02-REQ-44, E02-REQ-45]
okrs: [OKR-1]
invariants: [INV-01, INV-03, INV-05, INV-07, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [2]
refined: true
hitl: false
risk: high
---

# See thumbnails in a listing

## Description

Listings show thumbnails of JPEG, PNG and GIF files, as rows or as a grid, made under hard limits and kept in a capped cache. Every other type shows a placeholder.

## Requirements

In the listing:

- **E02-REQ-32 — Thumbnails:** WHEN a listing shows a JPEG, PNG or GIF file, Shelf shall show its thumbnail beside the name.
- **E02-REQ-32 — Opens the file:** WHEN the account chooses a thumbnail, Shelf shall open the file's detailed view.
- **E02-REQ-32 — Listing stays quick:** WHEN Shelf builds a listing, Shelf shall read no file contents.
- **E02-REQ-33 — Placeholder:** IF a file has no thumbnail, THEN the listing shall show a placeholder for its kind.
- **E02-REQ-33 — Failed thumbnail:** IF a thumbnail request fails, THEN the page shall show the placeholder instead.
- **E02-REQ-34 — Rows or grid:** WHEN the account chooses rows or grid, Shelf shall show the listing that way.
- **E02-REQ-34 — Rows by default:** WHEN the address holds no choice, Shelf shall show rows.
- **E02-REQ-34 — Choice in the address:** Shelf shall keep the choice in the address through sorting, subfolders, Up, the detailed view and back.
- **E02-REQ-34 — Same entries:** The grid shall show the same entries, order and notices as the rows, folders first.
- **E02-REQ-35 — Only near the screen:** The listing shall request only the thumbnails on or near the screen.

Making one:

- **E02-REQ-36 — Size:** Each thumbnail shall be a new JPEG of at most 512 pixels on its longer side.
- **E02-REQ-36 — Upright:** WHEN a photo records a rotation, Shelf shall turn its thumbnail upright.
- **E02-REQ-36 — Clean:** Each thumbnail shall hold none of the original's metadata.
- **E02-REQ-36 — Response:** The thumbnail route shall send `image/jpeg`, `inline`, with the files-route headers.
- **E02-REQ-36 — No thumbnail:** IF a file has no thumbnail, THEN the thumbnail route shall answer the same 404.
- **E02-REQ-37 — Memory:** IF the header shows that a decode would need over 500 MB, THEN Shelf shall refuse it before allocating an image.
- **E02-REQ-37 — File size:** IF an image file is over 300 MB, THEN Shelf shall not decode it.
- **E02-REQ-38 — Time limit:** IF a decode has run for 10 s, THEN Shelf shall stop it at the decoder's next read.
- **E02-REQ-38 — Client gone:** IF the client leaves, THEN Shelf shall stop its decode or its wait.
- **E02-REQ-39 — One at a time:** Shelf shall run at most one thumbnail decode at once in the whole process.
- **E02-REQ-39 — Waiting is safe:** WHILE a thumbnail request waits its turn, the response write limit shall not end it.
- **E02-REQ-40 — Decoder panic:** IF a decoder panics, THEN Shelf shall count that thumbnail as failed and keep serving.
- **E02-REQ-41 — Failures remembered:** IF a file was refused or its decode failed, THEN Shelf shall remember that in the cache until the file changes.
- **E02-REQ-41 — No second try:** WHILE a failure is remembered, Shelf shall not decode that file.
- **E02-REQ-41 — Disk errors pass:** IF a decode failed because the disk could not be read, THEN Shelf shall not remember it as failed.
- **E02-REQ-41 — Leaving is not a failure:** IF a decode stopped because its client left, THEN Shelf shall not remember it as failed.

The cache:

- **E02-REQ-42 — Place:** Shelf shall keep thumbnails only in `/config/state/thumbs`.
- **E02-REQ-42 — Key:** Shelf shall key an entry by SHA-256 over format version, folder name, path, size and modified time, each after its length.
- **E02-REQ-42 — No path in `state`:** `state` shall take the key as 32 bytes, never as text (INV-01).
- **E02-REQ-42 — Whole entries:** Shelf shall write each entry to a temporary file, then rename it.
- **E02-REQ-43 — Cap:** WHEN the cache would pass 512 MB, Shelf shall remove the oldest-made entries first.
- **E02-REQ-43 — Failures are bounded:** Shelf shall count each entry, remembered failures included, as at least 4 kB toward the cap.
- **E02-REQ-44 — Cannot be written:** IF a cache write fails, THEN Shelf shall still serve the thumbnail.
- **E02-REQ-45 — Access first:** Shelf shall verify the link and open the file before it looks in the cache.
- **Route contract:** `docs/routes.md` shall list the thumbnail route and the rows-or-grid address value.
- **Backups:** `docs/install.md` shall say how to leave the `thumbs` folder out of a backup.

## Invariants & Boundaries

- Binding invariants: `INV-01` (no path reaches `state`), `INV-03` (a link for each thumbnail), `INV-05` (content headers on thumbnails), `INV-07` (a cache entry changes nothing a user sees), `INV-15` (standard library only)
- Threat rows and their negative tests here: D5, I1 (the cache).
- Must not change: a 1,000-file listing stays within 2 s (OKR-5, story 1.8).
- Not here: thumbnails of WebP, HEIC and video. HEIC and video come in E03, inside the sandbox. A new format decoded in the Shelf process needs a new ADR.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E02-REQ-32, 33 | A folder with JPEG, PNG, GIF, WebP, MP4 and PDF files | Three thumbnails, three placeholders | Integration test and browser test |
| E02-REQ-32 | A listing of 1,000 photos | No file opened for reading; listed within 2 s | Counting fake; timed test in CI |
| E02-REQ-33 | A damaged JPEG | Its placeholder in the browser | Browser test |
| E02-REQ-34 | Grid chosen, then sort, open a subfolder, open a photo, go back | Grid throughout; rows at an address with no choice | Integration test |
| E02-REQ-35 | A folder of 500 photos, opened and not scrolled | Requests only near the screen | Browser test |
| E02-REQ-36 | One photo for each of the eight recorded rotations, one with a location | Upright; 512 pixels or less; no metadata in the bytes | Table test |
| E02-REQ-37 (D5) | A header claiming 65,535 × 65,535 pixels; the ADR's crafted progressive JPEGs; a file over 300 MB | Refused, with no image allocated | Limit tests |
| E02-REQ-36, 37 (D5) | Random bytes to the rotation parser, and to the size estimate | No panic, no hang | Fuzz tests in CI |
| E02-REQ-37 (D5) | Normal, progressive and 16-bit files of known size | The estimate is not below the memory measured | Measuring test |
| E02-REQ-38 (D5) | A reader that never ends; a client that leaves | The decode stops, and the next one starts | Fake-clock test |
| E02-REQ-39 | Several requests at once; one that waits past the write limit | One decode at a time; every thumbnail arrives | Concurrency test with a short limit |
| E02-REQ-40 | A decoder made to panic | A failed thumbnail; the next request works | Unit test |
| E02-REQ-41 | A failed file asked for twice, then changed; a decode whose client left; a disk read error | One decode, then another after the change; decoded again; decoded again | Counting test |
| E02-REQ-42 | Fields shifted between folder name and path; a file changed in place | Different keys | Unit test |
| E02-REQ-43 | Writes past a small test cap: thumbnails, then failures only | The oldest entries go; the total stays under the cap | Unit test |
| E02-REQ-44 | A full disk; no state directory | The thumbnail is served; one log line with no path | Negative test |
| E02-REQ-45 (I1) | A cached entry, then: an altered link; an ended session; the file made unreadable; the file swapped for a link that leads out | 404 for each | Negative test |
| E02-REQ-45 (I1) | A cached entry, and an account without that folder | No link to it, and 404 for the page | AuthZ test |
| E02-REQ-36 | A JPEG's thumbnail; a PDF, a WebP and a renamed text file on the thumbnail route | `image/jpeg`, `inline`, all headers; the same 404 | Header test |

Verify: in the dev stack, a folder of photos shows upright thumbnails as rows and as a grid. The crafted images are refused or stopped in time in CI, while Shelf keeps serving.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/epic-view-media.md, section Requirements
- decision — _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md, sections Decision, Consequences and Confirmation
- security — _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md, sections Thumbnail cache and Risk decisions
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, sections Design paradigm and boundaries (`media`, `state`) and Structural seed and operations
- contract — docs/routes.md, section Listings
- security — docs/security-invariants.md, INV-01, INV-03, INV-05, INV-07, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Denial of service (D5)

## Notes

- High risk: one check beyond the criteria — run the ADR's crafted files against the release build and record its peak memory here. The limit is about 510 MB with nothing playing (200 MB before 2026-12-30).
- The memory limit refuses some honest files, such as an 8-bit PNG over about 120 MP. They show a placeholder, as the ADR accepts.
- While the cache cannot be written, a failure is not remembered, so the file is tried again. One decode at a time still bounds the cost.
- The time limit can overrun by under 1 s, because the decoder is only stopped when it reads (the ADR's estimate).
- Run the filesystem and cache tests with `TMPDIR` on `/data` too (E01 retrospective).
- Result: 2026-12-30 — the release build, with the ADR's kinds of crafted files made again for this, never held more than 192 MB (`VmHWM`, on this machine, all files in a row and then all at once, twice each). It holds 12 MB when idle, and 17 MB a few seconds after. The 12 MP progressive JPEG with 1,000 scans took 1.7 s and 104 MB; the 20 MP 16-bit PNG 0.3 s and 175 MB; a 22 MP one, just under the limit, 190 MB; the slowest file just under the limit took 3.4 s. The 49 MP and 256 MP progressive JPEGs, a 139 MB PNG of 48 MP and a file just over 100 MB were refused within 1 ms (E02-REQ-37).
- Result: 2026-12-30 (author, after publishing) — grid, detailed view and back to the grid works. An MKV had the placeholder for "other file" (E02-REQ-33); fixed. In a folder of scans only one thumbnail showed, because of the limits (E02-REQ-37). The 38 PNG and JPEG files listed there:
  - The PNGs are 205 to 270 MB and 98 to 110 MP: over both limits.
  - `M1.jpg` and `M2.jpg` are 27 MB and 22 MP, but progressive. With full color planes, as Photoshop saves at high quality, the estimate is about 336 MB. (The color sampling itself was not checked; with 2 by 2 sampling it would be about 170 MB, and allowed.) M3 to M8 look the same by size.
  - `Ova01.jpg`, progressive with 10.6 MP, is estimated at 163 MB at most, and has its thumbnail.
  - So a progressive JPEG with full color planes is refused from about 11.7 MP. A normal JPEG of that kind is allowed to about 58 MP.
- Decision: 2026-12-30 (author) — reported that search results have no thumbnails, so they now show the same pictures as a listing, in rows only.
- Result: 2026-12-30 (author) — search results show their pictures after the update.
- Decision: 2026-12-30 (author) — the limits go up, from 180 to 500 MB of memory and from 100 to 300 MB for the file, so that these scans get thumbnails. The results above are from before. The [ADR](../../../decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md#amendment-2026-12-30) has the measurements. The key's format version is now 2, so files that were refused are tried again.
- Open: the look on the iPhone, and at the folder of scans with the new limits.
