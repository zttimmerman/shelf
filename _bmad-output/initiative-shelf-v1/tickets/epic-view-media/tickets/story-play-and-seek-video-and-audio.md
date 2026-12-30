---
id: 2
type: story
title: "Play and seek video and audio"
parent: epic-view-media
covers: [E02-REQ-07, E02-REQ-24, E02-REQ-25, E02-REQ-26, E02-REQ-27, E02-REQ-28, E02-REQ-29, E02-REQ-30, E02-REQ-31]
okrs: [OKR-3, OKR-4]
invariants: [INV-03, INV-05, INV-08]
context:
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [1]
refined: true
hitl: true
risk: high
---

# Play and seek video and audio

## Description

Video and audio play and seek in the browser's own player, and a long film neither stops nor loses its session while it plays. The author checks their test files on their iPhone and Mac.

## Requirements

- **E02-REQ-24 — Player:** WHEN the file is video or audio in the type table, the detailed view shall show the browser's own player with its controls.
- **E02-REQ-24 — No player library:** The detailed view shall load no player code but Shelf's own small script.
- **E02-REQ-07 — Cannot play:** IF the browser cannot play the file, THEN the detailed view shall say so.
- **E02-REQ-25 — Ranges:** WHEN a player asks for a byte range, Shelf shall send only that range, with status 206.
- **E02-REQ-25 — Bad range:** IF a range lies outside the file, THEN Shelf shall answer 416 with the files-route headers.
- **E02-REQ-25 — Bytes in the log:** WHEN Shelf finishes a request, its request log line shall hold the number of body bytes sent.
- **E02-REQ-26 — Long responses:** WHILE the client keeps accepting data, Shelf shall not end a file response because of its age.
- **E02-REQ-27 — Stuck client:** IF a client accepts no data for 60 s, THEN Shelf shall close the connection.
- **E02-REQ-28 — Playing keeps the session:** WHILE a file response sends data, Shelf shall count session activity at least once a minute.
- **E02-REQ-29 — Session ends mid-response:** IF the session ends during a file response, THEN Shelf shall stop the response within a minute.
- **E02-REQ-30 (OKR-3) — Test set opens:** The author shall record which JPEG, PNG and MP4 test files open, and seek, on their iPhone and Mac.
- **E02-REQ-31 (OKR-4) — Quick start:** WHEN the author plays a test MP4 over Tailscale, the first frame shall show within 5 s.

## Invariants & Boundaries

- Binding invariants: `INV-03` (a link on every files route), `INV-05` (content headers on partial responses too), `INV-08` (session limits enforced on the server)
- Threat rows and their negative tests here: D2 (streams).
- Must not change: the 12-hour session limit holds during playback. The app listener keeps its fixed 60 s write limit.
- Not here: MKV (E03), video thumbnails (E03), and any limit on how many files one account streams at once (accepted for v1 in the review).

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E02-REQ-24 | An MP4 and an MP3 | A `<video>` and an `<audio>` with controls, from the files port | Integration test |
| E02-REQ-07 | A text file renamed to `.mp4` | The message in the browser | Browser test |
| E02-REQ-25 | First, middle and open-ended ranges; one past the end | 206 with exactly those bytes; 416; every files-route header on both, `Cache-Control` included | Table test |
| E02-REQ-25 | A whole file, a range, and a client that leaves early | The log line's byte count matches what was sent, and the line holds no link | Log test |
| E02-REQ-26 (D2) | A client that reads slowly but steadily past the write limit | The whole file arrives | Test with a short limit |
| E02-REQ-27 (D2) | A client that stops reading | The connection closes after the limit, and nothing is left running | Stuck-client test with a short limit |
| E02-REQ-28 | One response of three simulated hours | The session is still active | Fake-clock test |
| E02-REQ-29 | The session passes 12 hours, or ends, mid-response | The response stops within a simulated minute | Fake-clock test |
| E02-REQ-30, 31 | The author's JPEG, PNG and MP4 test files, on iPhone and Mac | All open; each MP4 seeks, and starts within 5 s | The author, on the devices |
| E02-REQ-25 (review B4) | An MP4 on the iPhone, with `Cache-Control: no-store` | Seeking near the end works, and the log's byte counts add up to less than the file | The author, on the iPhone |

Verify: on the author's iPhone, a test MP4 starts within 5 s over Tailscale and seeks without a full download. The stuck-client and fake-clock tests pass in CI.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/epic-view-media.md, section Requirements
- security — _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md, sections Long responses and Open questions
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md, section Decision (Keep-alive)
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, AD-5 and section Structural seed and operations
- security — docs/security-invariants.md, INV-03, INV-05, INV-08
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Denial of service (D2)

## Notes

- The author's step: open the JPEG, PNG and MP4 test files on the iPhone and Mac, seek each video, time play to first frame, and record the results here.
- If video does not seek on the iPhone with `no-store`, send `private, no-cache` for video instead, as the review decided. Record it here and in the header test.
- Try a `.mov` from the author's iPhone at the same time. If a device refuses it, its page shows the message; the row in the type table is then the author's call.
- `http.ServeContent` removes `Cache-Control` before it sends a 416, so a header set earlier is lost there.
- High risk: one check beyond the criteria — the author plays one film for over an hour, then seeks.
- Result: 2026-12-30 (author, over Tailscale, on the iPhone and the Mac) — JPEG, PNG and MP4 files open on both. MP4 seeks and goes on after a pause on both (E02-REQ-30).
- Decision: 2026-12-30 — video keeps `Cache-Control: no-store`, because it seeks on the iPhone with it (review B4).
- Result: 2026-12-30 — in the author's last 20 file requests, every media request was a range with status 206, and Shelf stopped none early. They cover 57 MB of video in about 4 s. The file is about 229 MB (author's estimate), so seeking did not download all of it (E02-REQ-25).
- Result: 2026-12-30 (author) — the MP4 started within 5 s on the iPhone and the Mac (E02-REQ-31).
- Result: 2026-12-30 (author) — an MP4 with E-AC-3 sound, going by its file name, shows its picture in Chrome with the sound icon greyed out, and pauses in a background tab. See `deferred-work.md`.
- Result: 2026-12-30 (author) — a 43-minute MP4 with AAC sound, set to loop in Chrome on the Mac, still played and seeked after about 70 minutes on one page, so playing keeps the session past its idle hour (E02-REQ-26, E02-REQ-28). A loop, not one film of over an hour.
- Open: no `.mov` was tried, because the author has none; its row in the type table stays.
