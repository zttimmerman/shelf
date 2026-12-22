---
type: epic
title: "Replace filebrowser"
parent: initiative-shelf-v1
covers: [CAP-6]
okrs: [OKR-1, OKR-2]
invariants: [INV-15]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
after: [epic-sign-in-and-browse, epic-view-media, epic-mkv-and-heic, epic-manage-files]
refined: false
risk: medium
---

# Replace filebrowser

## Description

The setup guide, release readiness (reproducible, signed images with an SBOM, threat T5), and a suite that attempts every applicable filebrowser and FileBrowser Quantum advisory.

## Outcome

An Unraid 7 operator already on Tailscale goes from adding the container to viewing a file within 30 minutes, and Shelf blocks every attack in the suite (OKR-2).

## Done when

- Shelf blocks every attack in the advisory suite.
- The timed setup run meets OKR-2 Passable (30 min) or better.
- The release image is reproducible, cosign-signed and ships with an SBOM.

## Boundaries

- Non-goal: public claims that Shelf is safer than Quantum.

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
