---
id: 2
type: story
title: "ADR for the development identity stand-in"
parent: epic-sign-in-and-browse
covers: [E01-REQ-03]
okrs: []
invariants: [INV-10, INV-11, INV-15]
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: []
refined: true
hitl: true
risk: high
---

# ADR for the development identity stand-in

## Description

An ADR defines how the docker-compose dev stack supplies Tailscale-style identity headers without Tailscale, and how production builds are proved not to contain that path. The author reviews and accepts the ADR.

## Requirements

- **E01-REQ-03 — Mechanism:** The ADR shall name how the stand-in supplies identity headers, as a separate proxy or as Shelf code.
- **E01-REQ-03 — Trust path:** The ADR shall keep INV-10: Shelf accepts stand-in headers only from a configured trusted proxy address.
- **E01-REQ-03 — Production exclusion:** The ADR shall state how production builds exclude the stand-in.
- **E01-REQ-03 — Fail closed:** The ADR shall state that a production build refuses any config that enables the stand-in (INV-11).
- **E01-REQ-03 — Negative tests:** The ADR shall name the tests that prove a production binary and image hold no stand-in path.
- **E01-REQ-03 — Dependencies:** IF the stand-in needs a new dependency, THEN the ADR shall carry its INV-15 case.
- **ADR status:** WHEN the author accepts the ADR, the ADR shall show status accepted with the date.

## Invariants & Boundaries

- Binding invariants: `INV-10` (trusted proxies only), `INV-11` (fail closed), `INV-15` (minimal dependencies)
- Threat rows: S1 (forged identity headers), S5 (no default credentials). A stand-in that ships in production would be a built-in way to claim any identity.
- Must not change: the production sign-in path in AD-2; the stand-in never weakens INV-10.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-03 | ADR | Mechanism, trust path, exclusion method, fail-closed rule, named negative tests | Author review |
| E01-REQ-03 | Production build, per the ADR's tests | No stand-in symbol, route, flag or config key is present | Test named in the ADR; built in story 6 |
| E01-REQ-03 | Production config that enables the stand-in | Shelf refuses to start | Test named in the ADR; built in story 6 |

Verify: the ADR is accepted and lists the production-exclusion tests story 6 builds.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Coupling radar (development stack stand-in)
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2)
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Spoofing (S1, S5)
- security — docs/security-invariants.md, INV-10 and INV-11

## Notes

- High risk: one check beyond the criteria — the security review of story 6 confirms the production-exclusion tests run on the release build, not only on a test build.
