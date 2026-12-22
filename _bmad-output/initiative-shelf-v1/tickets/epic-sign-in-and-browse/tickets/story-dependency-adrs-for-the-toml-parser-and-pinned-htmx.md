---
id: 1
type: story
title: "Dependency ADRs for the TOML parser and pinned htmx"
parent: epic-sign-in-and-browse
covers: [E01-REQ-01, E01-REQ-02]
okrs: []
invariants: [INV-15]
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: []
refined: true
hitl: true
risk: medium
---

# Dependency ADRs for the TOML parser and pinned htmx

## Description

Two ADRs let story 5 add Shelf's first direct Go dependency and its one vendored front-end library under INV-15. The author reviews and accepts both ADRs; that review is the human step.

## Requirements

- **E01-REQ-01 — TOML parser ADR:** The TOML ADR shall name one parser module and an exact version.
- **E01-REQ-01 — Options:** The TOML ADR shall compare at least two parser modules and the option of a hand-written parser.
- **E01-REQ-01 — Unknown keys:** The TOML ADR shall show that the chosen parser can report unknown keys as an error.
- **E01-REQ-01 — Supply chain:** The TOML ADR shall record the module's transitive dependencies, licence, `govulncheck` result and last release date.
- **E01-REQ-01 — Allowlist:** The TOML ADR shall give the `depguard` allowlist entry that story 5 adds.
- **E01-REQ-02 — htmx version:** The htmx ADR shall name one htmx release and its SHA-256 checksum.
- **E01-REQ-02 — Vendored only:** The htmx ADR shall require htmx to be served from `/static`, never from a CDN.
- **E01-REQ-02 — Build check:** The htmx ADR shall define the build check that fails when the vendored file's checksum differs.
- **E01-REQ-02 — CSP fit:** The htmx ADR shall state the htmx settings that keep it working under the INV-06 CSP with no inline script or style.
- **ADR status:** WHEN the author accepts an ADR, the ADR shall show status accepted with the date.

## Invariants & Boundaries

- Binding invariants: `INV-15` (minimal, verified dependencies)
- Threat row: T5 (supply chain). The signed, reproducible release is E05.
- Must not change: no Go code or `go.mod` lands in this story; story 5 adds the module.
- ADRs go under `_bmad-output/initiative-shelf-v1/`, as the security invariants require.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-01 | TOML ADR | One module and exact version; options table; unknown-key evidence; supply-chain facts; allowlist entry | Author review |
| E01-REQ-01 | Unknown key in a sample TOML file | The chosen parser reports the key (shown in the ADR) | Snippet or test output in the ADR |
| E01-REQ-02 | htmx ADR | One release, its SHA-256, the build check, CSP-safe settings | Author review |
| E01-REQ-02 | Vendored file changed by one byte | The defined build check fails | Described in the ADR; built in story 5 |

Verify: both ADR files exist with status accepted, and the TOML ADR's allowlist entry names only the chosen module.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Explicitly deferred decisions
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Consistency conventions (Config, Front end)
- security — docs/security-invariants.md, INV-06 and INV-15

## Notes

- Decision: 2026-12-22 — the two ADRs share one story because both are supply-chain pins that gate story 5.
