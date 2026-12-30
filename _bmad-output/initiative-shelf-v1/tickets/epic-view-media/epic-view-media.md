---
type: epic
title: "View media"
parent: initiative-shelf-v1
covers: [CAP-3]
okrs: [OKR-1, OKR-3, OKR-4]
invariants: [INV-01, INV-03, INV-04, INV-05, INV-06, INV-07, INV-08, INV-10, INV-14, INV-15]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md
  - _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
companions:
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md
  - _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md
after: [epic-sign-in-and-browse]
refined: true
risk: high
---

# View media

## Description

Images, video, audio and text that the browser supports open in the web UI, with thumbnails in the listing. The app port shows a page for each file; the bytes come from viewing links on the files port. This is the first epic that serves file contents. It owns the detailed view, the viewing link format, the [table of file types](file-types.md) and the thumbnail cache.

## Outcome

The author opens a photo or MP4 on their phone in the detailed view, seeks it without a full download, and moves to the next file or back to the folder (OKR-3, OKR-4).

## OKRs

| ID | Measure | Baseline | Passable | Good | Excellent | How Measured | Owning Stories |
| --- | --- | --- | --- | --- | --- | --- | --- |
| OKR-1 | Times the author goes back to filebrowser | Every use | 2 or fewer in 30 days | 0 in 30 days | 0 in 90 days | The author's tally, read on day 30 and day 90 after E05 | All; no measurement in this epic |
| OKR-3 | Share of test files that open on phone and laptop without a full download, with working seeking | Not measured | 100% of JPEG, PNG, MP4 (H.264), MKV (H.264); 90% of MKV (HEVC) | Passable formats plus HEIC | Good, plus video that needs full conversion | Manual run of the test set. This epic runs its JPEG, PNG and MP4 files; E03 the rest | 2 |
| OKR-4 | Time from play to first frame, over Tailscale | Not measured | 5 s | 3 s | 1 s | Timed on the test set's MP4 files; E03 times MKV | 2 |

## Invariants

Binding as written in [docs/security-invariants.md](../../../../docs/security-invariants.md); this epic adds none.

- **INV-01 — Confined file access:** Shelf shall open every served file only through `internal/fsroot`, and give `state` no request-derived path.
- **INV-03 — Deny by default:** Every files route shall need a valid viewing link, and every `/view/` route view access to its folder.
- **INV-04 — Validated paths:** IF a path from an address or a viewing link is invalid, THEN Shelf shall reject it before it reaches `fsroot`.
- **INV-05 — Content off the app origin:** Shelf shall serve file bytes only from files-port routes with the content headers.
- **INV-06 — Strict app pages:** Shelf shall send the exact INV-06 policy on every app page; `frame-src` joins it with story 5.
- **INV-07 — GET changes nothing:** No GET or HEAD request in this epic shall change anything a user can see.
- **INV-08 — Server-side sessions:** Shelf shall keep the viewing link ID separate from the session ID.
- **INV-10 — Trusted proxies:** IF identity or forwarding headers reach the files listener from an untrusted peer, THEN Shelf shall remove them.
- **INV-14 — No leaked secrets:** Shelf shall keep viewing links and file contents out of logs and errors.
- **INV-15 — Minimal dependencies:** Shelf shall add a dependency, test tools included, only as INV-15 allows.

Threat rows this epic owns, with negative tests in the stories: S1 (files listener), T1 and T2 (opening a file), I1, I2, I3 (file names, frame), I4 (viewing links), D2 (streams), D5 (thumbnails).

## Requirements

"Review" below is the [security review](../../review-e02-security-2026-12-29.md).

The detailed view:

- **E02-REQ-01 — Own address:** WHEN a permitted account opens `/view/{folder}/{path…}` for a file, Shelf shall show that file's detailed view.
- **E02-REQ-02 — Refusals look alike:** IF the path is bad, missing, not a regular file or in an unpermitted folder, THEN Shelf shall answer the same 404.
- **E02-REQ-03 — Names are links:** WHEN a listing or search result shows a file with a valid path, Shelf shall link its name to its detailed view.
- **E02-REQ-04 — Photo:** WHEN the file is an image or SVG in the type table, the detailed view shall show it, scaled to fit the page.
- **E02-REQ-05 — Back to the folder:** The detailed view shall link to the file's folder, in the sort order the address holds.
- **E02-REQ-06 — Type not shown:** IF Shelf cannot show the file's type, THEN the detailed view shall say so and hold no viewing link.
- **E02-REQ-07 — Browser cannot show it:** IF the browser cannot show or play the file, THEN the detailed view shall say so.
- **E02-REQ-08 — Misleading names:** WHEN a name holds control or text-direction characters, or outer spaces, Shelf shall show a visible mark for each.

Viewing links (review, [viewing link rules](../../review-e02-security-2026-12-29.md#viewing-link-rules)):

- **E02-REQ-09 — Minting:** Shelf shall mint a viewing link only after `authz` allows the session's account to view the file.
- **E02-REQ-10 — One meaning:** Shelf shall sign a link's version, purpose, link ID, issue time, folder name and path, so no two sets give equal bytes.
- **E02-REQ-11 — Bad link:** IF a link is altered, over 8 KB, or not in Shelf's exact spelling, THEN Shelf shall refuse it before reading its fields.
- **E02-REQ-12 — Wrong purpose:** IF a link's signed purpose is not `view`, THEN the viewing routes shall refuse it.
- **E02-REQ-13 — Ends with the session:** IF the session that minted a link has ended, THEN Shelf shall refuse the link.
- **E02-REQ-14 — One file, read-only:** A viewing link shall open only its own file and what Shelf makes from it, by GET or HEAD.
- **E02-REQ-15 — Counts as activity:** WHEN the files listener accepts a link, Shelf shall count activity in the session that minted it.
- **E02-REQ-16 — Links stay out of logs:** Shelf shall write no viewing link, or part of one, to any log line.

File responses:

- **E02-REQ-17 — Regular files only:** IF a link's path is not a regular file inside its folder, THEN `fsroot` shall refuse it without waiting.
- **E02-REQ-18 — Fixed types:** Shelf shall take each file response's media type and disposition only from the [table of file types](file-types.md).
- **E02-REQ-19 — Headers:** Shelf shall send the review's [headers for files routes](../../review-e02-security-2026-12-29.md#headers-on-every-files-route) on every response its files handler gives, errors included.
- **E02-REQ-20 — One 404:** IF Shelf refuses a files request or cannot read its file, THEN Shelf shall answer the same 404.
- **E02-REQ-21 — Proxy headers filtered:** The files listener shall run the identity filter with the app listener's `trusted_proxies`.
- **E02-REQ-22 — Link is the only proof:** The files listener shall take access only from a viewing link, never from a cookie or a login header.
- **E02-REQ-23 — No script runs:** IF a script in a user's HTML or SVG file runs in a browser, THEN the browser test shall fail the build.

Video and audio (review, [long responses](../../review-e02-security-2026-12-29.md#long-responses)):

- **E02-REQ-24 — Player:** WHEN the file is video or audio in the type table, the detailed view shall show the browser's own player.
- **E02-REQ-25 — Ranges:** WHEN a player asks for a byte range, Shelf shall send only that range.
- **E02-REQ-26 — Long responses:** WHILE the client keeps accepting data, Shelf shall not end a file response because of its age.
- **E02-REQ-27 — Stuck client:** IF a client accepts no data for 60 s, THEN Shelf shall close the connection.
- **E02-REQ-28 — Playing keeps the session:** WHILE a file response sends data, Shelf shall count session activity at least once a minute.
- **E02-REQ-29 — Session ends mid-response:** IF the session ends during a file response, THEN Shelf shall stop the response within a minute.
- **E02-REQ-30 (OKR-3) — Test set opens:** The author shall record which JPEG, PNG and MP4 test files open, and seek, on their iPhone and Mac.
- **E02-REQ-31 (OKR-4) — Quick start:** WHEN the author plays a test MP4 over Tailscale, the first frame shall show within 5 s.

Thumbnails ([ADR](../../decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md); review, [thumbnail cache](../../review-e02-security-2026-12-29.md#thumbnail-cache)):

- **E02-REQ-32 — Thumbnails in the listing:** WHEN a listing shows a JPEG, PNG or GIF file, Shelf shall show its thumbnail beside the name.
- **E02-REQ-33 — Placeholder:** IF a file has no thumbnail, THEN the listing shall show a placeholder for its kind.
- **E02-REQ-34 — Rows or grid:** WHEN the account chooses rows or grid, Shelf shall show the listing that way and keep the choice in the address.
- **E02-REQ-35 — Only near the screen:** The listing shall request only the thumbnails on or near the screen.
- **E02-REQ-36 — Upright and clean:** Each thumbnail shall be an upright JPEG of at most 512 pixels a side, with none of the original's metadata.
- **E02-REQ-37 — Refuse before decoding:** IF a decode would need over 180 MB, or the file is over 100 MB, THEN Shelf shall not decode it.
- **E02-REQ-38 — Time limit:** IF a decode runs for 10 s or its client leaves, THEN Shelf shall stop it.
- **E02-REQ-39 — One at a time:** Shelf shall run at most one thumbnail decode at once.
- **E02-REQ-40 — Decoder panic:** IF a decoder panics, THEN Shelf shall count that thumbnail as failed and keep serving.
- **E02-REQ-41 — Failures remembered:** IF a file was refused or its decode failed, THEN Shelf shall remember that in the cache until the file changes.
- **E02-REQ-42 — Cache:** Shelf shall keep thumbnails in `/config/state/thumbs`, under a SHA-256 key made as the review sets.
- **E02-REQ-43 — Cache cap:** WHEN the cache would pass 512 MB, Shelf shall remove the oldest-made entries first.
- **E02-REQ-44 — Cache cannot be written:** IF a cache write fails, THEN Shelf shall still serve the thumbnail.
- **E02-REQ-45 — Access before cache:** Shelf shall verify the link and open the file before it looks in the cache.

Moving between files:

- **E02-REQ-46 — Next and previous:** The detailed view shall link to the next and previous files that Shelf can show, in the listing's order.
- **E02-REQ-47 — Ends:** WHILE the file is the first or last that Shelf can show, the detailed view shall leave out that link.
- **E02-REQ-48 — Swipe:** WHEN the account swipes sideways on a photo, the detailed view shall open the next or previous file.
- **E02-REQ-49 — Zoomed photo:** WHILE a photo is zoomed in, a swipe shall not change the file.

Text ([ADR](../../decision-record-text-frame/decision-record-text-frame.md)):

- **E02-REQ-50 — Text frame:** WHEN the file is text in the type table, the detailed view shall show it in an `<iframe sandbox="">` from the files port.
- **E02-REQ-51 — Always plain:** The text route shall send every file as `text/plain; charset=utf-8`.
- **E02-REQ-52 — First 1 MB:** The text route shall send no more than the first 1,000,000 bytes of a file.
- **E02-REQ-53 — Cut notice:** IF a text file is over 1,000,000 bytes, THEN the detailed view shall say that only the start is shown.
- **E02-REQ-54 — UTF-16:** WHEN a text file starts with a UTF-16 byte order mark, the text route shall convert it to UTF-8.
- **E02-REQ-55 — Frame policy:** Shelf shall add `frame-src <files origin>`, and nothing else, to the INV-06 policy on every app response.

## Story Coverage Matrix

| Story | Chunky Vertical Slice | Requirements Covered | Binding Invariants | OKRs Moved |
| --- | --- | --- | --- | --- |
| **1** | Open a photo in the detailed view | E02-REQ-01 … E02-REQ-23 | INV-01, INV-03, INV-04, INV-05, INV-06, INV-08, INV-10, INV-14, INV-15 | OKR-1 |
| **2** | Play and seek video and audio | E02-REQ-07 (players), E02-REQ-24 … E02-REQ-31 | INV-03, INV-05, INV-08 | OKR-3, OKR-4 |
| **3** | See thumbnails in a listing | E02-REQ-32 … E02-REQ-45 | INV-01, INV-03, INV-05, INV-07, INV-15 | OKR-1 |
| **4** | Move between files | E02-REQ-46 … E02-REQ-49 | INV-03, INV-06 | OKR-1 |
| **5** | Read a text file | E02-REQ-50 … E02-REQ-55, E02-REQ-23 (framed text) | INV-03, INV-05, INV-06 | OKR-1 |

## Done when

- An MP4 plays and seeks on the author's phone without a full download (PRD check for E02).
- Every JPEG, PNG and MP4 in the author's test set opens on their iPhone and Mac (this epic's part of OKR-3 Passable), and each MP4 shows its first frame within 5 s (OKR-4 Passable).
- The header test passes on every response of the files handler and every type in the table, and the viewing links ADR's negative tests run on every build.
- A browser test loads HTML and SVG files that hold scripts, and framed text, and fails if any script runs.
- The negative tests for S1 (files listener), T1, T2, I1, I2, I3, I4, D2 and D5 run on every build and pass.

## Boundaries

- Non-goal: MKV and HEIC, and video thumbnails (E03). Until then both types show "Shelf cannot show this type", and a video shows a placeholder.
- Non-goal: a download button (E04, which audits downloads). The detailed view offers no way to save a file beyond the browser's own.
- Non-goal: formatted Markdown or RTF, previews in a modal, and PDF.
- Touch point: E03 plugs its players into the detailed view, and uses the thumbnail cache and viewing links; owner: epic-view-media.
- Touch point: E04's audited download gets its own signed link purpose, so neither kind of link works as the other; owner: epic-manage-files.

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map (E02)
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-5, Consistency conventions, Structural seed and operations)
- security — _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md, section Remediation plan
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
- security — docs/security-invariants.md
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md

## Notes

- Decision: 2026-12-29 — the author agreed five stories, in this order, as one lane: (1) open a photo in the detailed view, (2) play and seek video and audio, (3) see thumbnails in a listing, (4) move between files, (5) read a text file. All are high risk but 4, which is low.
- Decision: 2026-12-29 — the epic's risk is high, not medium: it is the first to serve file contents. High-risk stories get the thorough review, and filesystem tests run with `TMPDIR` on `/data` (E01 retrospective, process lessons).
- Decision: 2026-12-29 — the [security review](../../plan-e02-security-review.md) runs before the requirements and story files are written. It can change stories 3 and 5.
- Decision: 2026-12-29 — F13 (the files listener filters identity headers) and F19 (misleading file names, in the detailed view and the listing) go into story 1. The vendored-file checksum rule (A11) is already enforced by `TestVendoredFilesMatchPins`.
- Decision: 2026-12-29 — text preview covers `.txt`, `.md`, `.rtf` and other common text types, all as plain source. Every file preview has its own address, which can open in a new tab. This replaces the modal agreed earlier the same day.
- Decision: 2026-12-29 — text preview shows the first 1 MB, with a notice when the rest is cut off. It reads UTF-8, and UTF-16 when the file is marked as such.
- Decision: 2026-12-29 — the author wants video thumbnails if possible, as a separate story if they are too much here. They need the E03 sandbox, so they are saved for E03. Until then a video shows a placeholder.
- Decision: 2026-12-29 — the [security review](../../review-e02-security-2026-12-29.md) is done. Its [remediation plan](../../review-e02-security-2026-12-29.md#remediation-plan) gives each story its acceptance criteria. Text shows in a sandboxed frame ([ADR](../../decision-record-text-frame/decision-record-text-frame.md)), and thumbnails use Go's own decoders under limits ([ADR](../../decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)).
- Decision: 2026-12-29 — the thumbnail cache is in `/config/state/thumbs`, at most 512 MB, oldest-made first out.
- Decision: 2026-12-29 — next and previous step only through files that Shelf can show; the others are skipped (author).
- Decision: 2026-12-29 — a file in the search results links to its detailed view, in story 1 (author).
- Decision: 2026-12-29 (author) — a listing shows rows with small thumbnails by default, and a switch changes to a grid of larger ones. A grid suits photos, and rows suit films and documents. The choice sits in the address, like the sort order, so opening a subfolder and going back keep it. Shelf does not remember it between visits.
- Decision: 2026-12-29 (author) — swiping works on photos only. A video player uses a sideways drag to seek, and touches inside the text frame never reach the page. Next and Previous are on every page.
- Decision: 2026-12-29 (author) — Next and Previous stop at the ends of the folder and do not wrap around.
- Decision: 2026-12-29 (author) — every file in a listing is a link, also a type that Shelf cannot show. Its page says so.
- Decision: 2026-12-29 (author) — the extensions in [file-types.md](file-types.md), above all the text list and `.mov`, which story 2 tries on the author's devices.
- Decision: 2026-12-29 (author) — no epic PRD, UX run or `arch-epic` for E02, as for E01: stakes are personal, and the review and ADRs settle the contracts. Layout is the builder's call. Story 1 writes the viewing link format as `docs/viewing-links.md`.
- Decision: 2026-12-29 — each story waits for the one before it, because all of them change the detailed view, the listing or the files listener. This is the agreed lane, not a new order.
- Parked: OKR-1 (full switch) is read by the author on day 30 and day 90 after E05 ships; E02 makes no measurement for it.
- Parked: formatted preview of `.md` and `.rtf`, and previews in a modal, for a later epic. Formatting turns file contents into HTML, so it needs its own security review.
