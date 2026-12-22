---
id: 4
type: story
title: "ADR for audit log rotation and retention"
parent: epic-sign-in-and-browse
covers: [E01-REQ-05]
okrs: []
invariants: [INV-13]
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: []
refined: true
hitl: true
risk: low
---

# ADR for audit log rotation and retention

## Description

An ADR sets how the audit log under `/config` rotates and how long it is kept, so story 6 can write sign-in entries in their final form. The author reviews and accepts the ADR.

## Requirements

- **E01-REQ-05 — Rotation trigger:** The ADR shall state what triggers rotation, by size, by time, or not at all.
- **E01-REQ-05 — Retention:** The ADR shall state how many rotated files or days Shelf keeps.
- **E01-REQ-05 — Append-only:** The ADR shall show that the live log stays opened append-only through rotation (INV-13).
- **E01-REQ-05 — No lost lines:** The ADR shall state how an entry written during rotation still lands in exactly one file.
- **E01-REQ-05 — Disk bound:** The ADR shall state the most disk the audit log can use under `/config`.
- **E01-REQ-05 — Off-box copy:** The ADR shall state how the operator ships the log off the server (threat R2).
- **ADR status:** WHEN the author accepts the ADR, the ADR shall show status accepted with the date.

## Invariants & Boundaries

- Binding invariants: `INV-13` (audit, append-only)
- Threat row: R2 (audit log tampering).
- Must not change: the audit entry fields in INV-13; writes stay inside `state`.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-05 | ADR | Trigger, retention, append-only proof, no-loss rule, disk bound, off-box copy | Author review |

Verify: the ADR is accepted and its rotation and retention rules are concrete enough for story 6 to test.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Consistency conventions (Audit)
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Explicitly deferred decisions
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Repudiation (R2)
- security — docs/security-invariants.md, INV-13
