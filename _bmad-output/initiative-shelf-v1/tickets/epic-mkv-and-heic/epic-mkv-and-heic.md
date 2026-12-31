---
type: epic
title: "MKV and HEIC"
parent: initiative-shelf-v1
covers: [CAP-4]
okrs: [OKR-1, OKR-3, OKR-4]
invariants: [INV-02, INV-05, INV-15]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
after: [epic-view-media]
refined: false
risk: high
---

# MKV and HEIC

## Description

MKV plays by repackaging in ffmpeg compiled to WebAssembly, delivered as HLS with a master playlist (AD-1), and HEIC shows through its own WebAssembly decoder (AD-4). Starts with INV-15 ADRs for wazero, go-ffmpreg and gen2brain/heic. Threat rows: E5, D5.

## Outcome

An H.264 MKV and an HEVC MKV play and seek on the author's phone and Mac, and HEIC photos show in Chrome on the Mac (OKR-3, OKR-4).

## Done when

- An H.264 MKV and an HEVC MKV play and seek on the author's phone and Mac.
- The sandbox negative tests (no files, sockets or other paths; malicious corpus) pass.
- Memory during playback stays at or under 600 MB.

## Boundaries

- Non-goal: full video conversion and subtitles (post-v1).
- Saved for this epic: video thumbnails, as a story of their own, through the sandbox and into the thumbnail cache from E02 (author, 2026-12-29).
- Saved for this epic: one thumbnail decode takes one slot of the shared pool, so thumbnails and playback together stay near 600 MB ([security review](../../review-e02-security-2026-12-29.md#remediation-plan), C1). Since 2026-12-30 one decode can take 500 MB, so a slot is not enough: a large decode must also wait while something plays, or the 600 MB must change.

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
