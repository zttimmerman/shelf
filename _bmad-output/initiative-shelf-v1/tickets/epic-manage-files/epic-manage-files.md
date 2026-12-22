---
type: epic
title: "Manage files"
parent: initiative-shelf-v1
covers: [CAP-5]
okrs: [OKR-1]
invariants: [INV-03, INV-07, INV-12, INV-13]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
after: [epic-sign-in-and-browse, epic-view-media]
refined: false
risk: high
---

# Manage files

## Description

Every permitted account can download; view-and-modify accounts can upload, create folders, copy, rename, move and delete to trash, each audited. Threat rows: T3, T4, D1, R1.

## Outcome

The author tidies files from the web UI and the audit log records each download and change, with zero files lost or corrupted (OKR-1).

## Done when

- An interrupted upload leaves no partial file under the final name.
- The audit log records each download and change.
- Read-only mode removes every change route.

## Boundaries

- Non-goal: resumable uploads, folder zip download, text editing (post-v1).

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
