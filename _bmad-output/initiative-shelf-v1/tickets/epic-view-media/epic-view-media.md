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
risk: medium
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

- Non-goal: MKV and HEIC conversion (E03); downloads and changes (E04).
- Saved for this epic: swipe between files; back to the folder; open the detailed view in a new tab.

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
