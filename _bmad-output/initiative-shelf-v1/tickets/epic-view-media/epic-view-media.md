---
type: epic
title: "View media"
parent: initiative-shelf-v1
covers: [CAP-3]
okrs: [OKR-1, OKR-3, OKR-4]
invariants: [INV-03, INV-05, INV-06, INV-14]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
after: [epic-sign-in-and-browse]
refined: false
risk: high
---

# View media

## Description

Images, video, audio and text the browser supports open in the web UI, with thumbnails, from viewing links on the files port. E02 owns the detailed view, the viewing-link format and the thumbnail cache. Threat rows: I2, I3, D5 (thumbnails).

## Outcome

The author opens a photo or MP4 on their phone in the detailed view, seeks it without a full download, and moves to the next file or back to the folder (OKR-3, OKR-4).

## Done when

- An MP4 plays and seeks on the author's phone without a full download.
- The INV-05 header test passes on every files-port route, and the viewing-link negative tests from the viewing links ADR run on every build.
- A browser test loads HTML and SVG files with scripts and fails if any script runs (XSS follow-up in the spine).

## Boundaries

- Non-goal: MKV and HEIC conversion, and video thumbnails (E03); downloads and changes (E04).
- Saved for this epic: swipe between files; back to the folder; open the detailed view in a new tab.

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)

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
- Parked: formatted preview of `.md` and `.rtf`, and previews in a modal, for a later epic. Formatting turns file contents into HTML, so it needs its own security review.
