---
id: 3
type: story
title: "Landlock tested on the author's Unraid kernel"
parent: epic-sign-in-and-browse
covers: [E01-REQ-04]
okrs: []
invariants: [INV-01]
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: []
refined: true
hitl: true
risk: medium
---

# Landlock tested on the author's Unraid kernel

## Description

A small probe reports Landlock support inside a container on the author's Unraid 7 server, and an ADR sets Landlock as required or best-effort for v1. The author runs the probe on their server and accepts the ADR.

## Requirements

- **E01-REQ-04 — Probe:** The probe shall report the Landlock ABI version, or the reason Landlock is unavailable, inside a container.
- **E01-REQ-04 — Probe uses no exec:** The probe shall make the Landlock calls directly, with no external program (INV-02).
- **E01-REQ-04 — Author's server:** The ADR shall attach the probe output from a container on the author's Unraid 7 server.
- **E01-REQ-04 — Decision:** The ADR shall state whether Shelf requires Landlock or runs best-effort with a startup warning.
- **E01-REQ-04 — Rule set:** The ADR shall list the paths a Landlock rule set allows: the named folders, `/config` and nothing else, with view-only folders read-only.
- **E01-REQ-04 — Startup behaviour:** The ADR shall state what Shelf logs and does at startup for each probe result.
- **ADR status:** WHEN the author accepts the ADR, the ADR shall show status accepted with the date.

## Invariants & Boundaries

- Binding invariants: `INV-01` (Landlock is the second layer under `os.Root`)
- Threat rows: T2 (symlink escape, second layer), E2 (host compromise). The risk decision in the threat model already expects best-effort on Unraid; this story confirms it on the real kernel.
- Must not change: `os.Root` stays the main control whatever the outcome. Story 8 builds the startup self-test the ADR defines.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-04 | Probe in a container on the author's Unraid 7 server | ABI version or the unavailable reason | Author runs it; output in the ADR |
| E01-REQ-04 | Probe on a dev machine with Landlock | ABI version reported | Manual run |
| E01-REQ-04 | ADR | Decision, rule set, startup behaviour per result | Author review |

Verify: the ADR is accepted and carries the probe output from the author's server.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Explicitly deferred decisions
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Risk decisions (Landlock unavailable)
- security — docs/security-invariants.md, INV-01

## Notes

- The author's step: run the probe image on the Unraid server and paste its output.
