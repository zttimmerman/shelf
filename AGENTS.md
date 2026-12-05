# Shelf — agent context

Shelf is a secure, lightweight, self-hosted web file browser for servers: a single static Go binary, OIDC login (Pocket ID as the reference provider), server-rendered UI.

## Non-negotiable
- Read and follow `docs/security-invariants.md` (INV-01 … INV-16) on every task. Never weaken or bypass an invariant. If a task seems to need that, stop and ask.
- Threat model: `_bmad-output/initiative-shelf-v1/threat-model.md`. Product brief: `_bmad-output/initiative-shelf-v1/brief.md`.
- Every story that touches a threat row must include its negative tests as acceptance criteria.

## Stack (pending architecture doc)
- Go ≥ 1.24 (`os.Root`), `html/template` + small vanilla JS/htmx, TOML config, no database in v1.
- No new dependency without an ADR (INV-15).
