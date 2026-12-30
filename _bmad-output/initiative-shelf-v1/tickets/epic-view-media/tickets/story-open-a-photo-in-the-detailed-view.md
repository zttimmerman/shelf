---
id: 1
type: story
title: "Open a photo in the detailed view"
parent: epic-view-media
covers: [E02-REQ-01, E02-REQ-02, E02-REQ-03, E02-REQ-04, E02-REQ-05, E02-REQ-06, E02-REQ-07, E02-REQ-08, E02-REQ-09, E02-REQ-10, E02-REQ-11, E02-REQ-12, E02-REQ-13, E02-REQ-14, E02-REQ-15, E02-REQ-16, E02-REQ-17, E02-REQ-18, E02-REQ-19, E02-REQ-20, E02-REQ-21, E02-REQ-22, E02-REQ-23]
okrs: [OKR-1]
invariants: [INV-01, INV-03, INV-04, INV-05, INV-06, INV-08, INV-10, INV-14, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: []
refined: true
hitl: false
risk: high
---

# Open a photo in the detailed view

## Description

A permitted account opens a photo from a listing or search result at its own address, loaded through a signed viewing link on the files port. Every file response carries the content headers, and a browser test proves that no script in a user file runs.

## Requirements

The detailed view:

- **E02-REQ-01 — Own address:** WHEN a permitted account opens `/view/{folder}/{path…}` for a file, Shelf shall show that file's detailed view.
- **E02-REQ-02 — Refusals look alike:** IF the path is bad, missing, not a regular file or in an unpermitted folder, THEN Shelf shall answer the same 404.
- **E02-REQ-03 — From a listing:** WHEN a listing shows a file with a valid path, Shelf shall link its name to its detailed view, keeping the sort order.
- **E02-REQ-03 — From a search:** WHEN a search result is a file with a valid path, Shelf shall link its name to its detailed view.
- **E02-REQ-04 — Photo:** WHEN the file is an image or SVG in the type table, the detailed view shall show it in an `<img>` that fits the page.
- **E02-REQ-05 — Back to the folder:** The detailed view shall link to the file's folder, in the sort order the address holds.
- **E02-REQ-06 — Type not shown:** IF Shelf cannot show the file's type, THEN the detailed view shall say so and hold no viewing link.
- **E02-REQ-07 — Broken photo:** IF the browser cannot show the photo, THEN the detailed view shall say so.
- **E02-REQ-08 — Marked characters:** WHEN a name holds a control or text-direction character, Shelf shall show a visible mark in its place.
- **E02-REQ-08 — Marked spaces:** WHEN a name starts or ends with spaces, Shelf shall show each of those spaces visibly.
- **E02-REQ-08 — Everywhere:** Shelf shall mark names the same way in listings, search results and the detailed view.

Viewing links:

- **E02-REQ-09 — Minting:** Shelf shall mint a viewing link only after `authz` allows the session's account to view the file.
- **E02-REQ-09 — Fresh links:** WHEN a detailed view loads, Shelf shall mint a new viewing link.
- **E02-REQ-10 — Signed fields:** Shelf shall sign a link's version, purpose, link ID, issue time, folder name and path with HMAC-SHA256.
- **E02-REQ-10 — Lengths in front:** Shelf shall put the length of the folder name and of the path in front of each in the signed bytes.
- **E02-REQ-10 — Signing key:** WHEN Shelf starts, Shelf shall make a new signing key that it never writes down.
- **E02-REQ-10 — Link ID:** Shelf shall give each session a random link ID that is not its session ID.
- **E02-REQ-11 — Altered link:** IF a link's signature does not match in a constant-time comparison, THEN Shelf shall refuse it before reading its fields.
- **E02-REQ-11 — Long link:** IF a link is longer than 8 KB, THEN Shelf shall refuse it.
- **E02-REQ-11 — Other spelling:** IF a link does not encode back to exactly the same text, THEN Shelf shall refuse it.
- **E02-REQ-12 — Wrong purpose:** IF a link's signed purpose is not `view`, THEN the viewing routes shall refuse it.
- **E02-REQ-13 — Ends with the session:** IF the session that minted a link has ended, THEN Shelf shall refuse the link.
- **E02-REQ-14 — One file, read-only:** A viewing link shall open only its own file and what Shelf makes from it, by GET or HEAD.
- **E02-REQ-15 — Counts as activity:** WHEN the files listener accepts a link, Shelf shall count activity in the session that minted it.
- **E02-REQ-16 — Links stay out of logs:** Shelf shall write no viewing link, or part of one, to any log line.
- **Link contract:** `docs/viewing-links.md` shall describe the link format, its checks and its lifetime, for epics 3 and 4.
- **Route contract:** `docs/routes.md` shall list this story's routes on both listeners.

File responses:

- **E02-REQ-17 — Regular files only:** IF a link's path is not a regular file inside its folder, THEN `fsroot` shall refuse it without waiting.
- **E02-REQ-17 — Path checked again:** IF a link's path fails `ValidPath`, THEN Shelf shall refuse it without calling `fsroot`.
- **E02-REQ-18 — Fixed types:** Shelf shall take each file response's media type and disposition only from the table of file types.
- **E02-REQ-18 — Attachment names:** Shelf shall encode an attachment's file name so that no name can add or end a header.
- **E02-REQ-19 — Headers:** Shelf shall send the review's headers for files routes on every response its files handler gives, errors included.
- **E02-REQ-20 — One 404:** IF Shelf refuses a files request or cannot read its file, THEN Shelf shall answer the same 404.
- **E02-REQ-19 — Handler panic:** IF a files handler panics before it answers, THEN Shelf shall answer 500 with the files-route headers.
- **E02-REQ-20 — Cause logged:** IF the server cannot read a linked file, THEN Shelf shall log the cause under the request ID, without the path.
- **E02-REQ-21 — Proxy headers filtered:** The files listener shall run the identity filter with the app listener's `trusted_proxies`.
- **E02-REQ-22 — Link is the only proof:** The files listener shall take access only from a viewing link, never from a cookie or a login header.
- **E02-REQ-23 — No script runs:** IF a script in a user's HTML or SVG file runs in a browser, THEN the browser test shall fail the build.
- **E02-REQ-23 — Pinned tool:** The browser test shall use a tool already on the CI runner, or a pinned one with an accepted ADR if INV-15 needs it.

## Invariants & Boundaries

- Binding invariants: `INV-01` (confined file access), `INV-03` (a link on every files route), `INV-04` (validated paths), `INV-05` (content headers), `INV-06` (strict pages), `INV-08` (session ID never in a link), `INV-10` (trusted proxies), `INV-14` (no links in logs), `INV-15` (test tools)
- Threat rows and their negative tests here: S1 (files listener), T1, T2, I1, I2, I3, I4.
- Must not change: the app policy stays as INV-06 has it today. `frame-src` waits for story 5.
- Not here: players and range requests (story 2), thumbnails (3), next and previous (4), text (5). Until then, those types show "Shelf cannot show this type".
- This story owns `viewlink`, the files listener's headers, the type table in code, and the browser test. Stories 2, 3 and 5 build on them.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E02-REQ-01, 04 | A JPEG and an SVG opened from the listing | Page at `/view/…` with the picture from the files port | Integration test and browser test |
| E02-REQ-02 (I1) | Bad, missing, directory, FIFO, a link leading out, a folder the account may not see | The same 404 for each | Table test |
| E02-REQ-03, 05 | Listing sorted by size, descending; a search result | The view opens; the folder link gives the listing in the same order | Integration test |
| E02-REQ-06 | A PDF, an MKV and a file with no extension | The message; no files-port address in the page | Integration test |
| E02-REQ-07 | A text file renamed to `.jpg` | The message in the browser | Browser test |
| E02-REQ-08 (I3) | `photo\u202Egpj.exe`, a name of three spaces, a name with a newline | A visible mark for each, in all three places | Template test |
| E02-REQ-08 | A Hebrew or accented name | Shown unchanged | Template test |
| E02-REQ-09 | A detailed view loaded twice; one refused with 404 | Two different links; no link | Integration test |
| E02-REQ-10 | A link, decoded | Neither the session ID nor the CSRF token is in it | Unit test |
| E02-REQ-10 | Folder `a` with path `b/c`, and folder `a/b` with path `c`, and like pairs | Different signed bytes | Unit test |
| E02-REQ-11 | One changed, cut or added character; a foreign key; a line break; a second base64 spelling; 8 KB and one byte | 404 for each | Table test |
| E02-REQ-11 | Random link text | No panic; nothing accepted that Shelf did not mint | Fuzz test in CI |
| E02-REQ-12 | A correctly signed link with another purpose | 404 | Unit test |
| E02-REQ-13 | A session past 1 hour idle, past 12 hours, ended by another login, or before a restart | 404 | Fake-clock test |
| E02-REQ-14 | A link used by POST; a link edited to name another file or the parent folder | 404 | Negative test |
| E02-REQ-15 | Files requests past 61 simulated minutes; then none | Session active; then it ends at 60 minutes | Fake-clock test |
| E02-REQ-16 (I4) | Every files route and failure, with log capture | No link, or part of one, in any line, the server error log included | Log test |
| E02-REQ-17 (T1, T2) | A named pipe, a directory, a socket, a link that leads out, a file swapped for a link meanwhile | Refused at once; nothing read from outside | `fsroot` tests, with `TMPDIR` on `/data` too |
| E02-REQ-17 (T1) | Correctly signed links whose path has `..`, a leading `/`, NUL, a backslash, invalid UTF-8 or an empty part | 404; `fsroot` never called | Table test |
| E02-REQ-18 (I2) | Every row of the table, upper-case extensions, HTML saved as `.jpg`, a name with quotes and a line break | Exactly the table's type and disposition | Header test over the table |
| E02-REQ-19, 20 | Every files route, and an address with no route: success, each failure and a panic | All headers on each; every 404 byte for byte the same; 500 for the panic | Header test over the registry |
| E02-REQ-21 (S1) | A forged `X-Forwarded-For` from an untrusted peer | `identity.SourceIP` gives the peer | Integration test |
| E02-REQ-22 (S1) | A valid cookie and login header with no link; a valid link with another login's header | 404; the file | Integration test |
| E02-REQ-23 (I2) | HTML and SVG that hold scripts: as an `<img>`, opened directly, and served inline with the same headers by the test | No script runs | Browser test |
| E02-REQ-23 (review A4) | A form in that inline HTML, sent to the app | No request arrives, or it has `Origin: null` | Browser test |
| E02-REQ-23 (review B3) | An SVG with its own styles in an `<img>`, sent as `attachment` | It draws; whether its styles survive is recorded in Notes | Browser test |
| INV-06 | An image from any other origin; a script from the files port | The browser refuses both | Browser test |

Verify: in the dev stack, a photo opens from the listing and from a search, and the folder link goes back in the same order. An altered link gives 404. The browser test passes in CI.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/epic-view-media.md, section Requirements
- security — _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md, sections Viewing link rules, Type table, Headers on every files route, Identity on the files listener
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md, sections Decision and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md, section Consequences
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, AD-2 and section Consistency conventions (Addresses)
- contract — docs/routes.md
- security — docs/security-invariants.md, INV-01, INV-03, INV-04, INV-05, INV-06, INV-08, INV-10, INV-14, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)

## Notes

- High risk: one check beyond the criteria — the thorough review, with a security lens on `viewlink`, the regular-file open and the files listener.
- If the browser test shows a script running, or `Origin` other than `null`, stop and return to the security review (its Open questions).
- If the browser test needs a new tool with an ADR, the author accepts that ADR, and `hitl` becomes true.
- If an SVG loses its own styles, it looks plain. That is accepted, unless the author asks for an ADR.
- This story closes F13 (files-listener filter, also in [deferred work](../../../deferred-work.md)) and F19 (misleading names) from the E01 retrospective.
- `.html` files are attachments until story 5, so the test serves HTML inline itself, with the real headers, to prove that the sandbox holds.
