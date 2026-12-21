# Shelf — agent context

Shelf is a secure, lightweight, self-hosted web file browser for servers: a single static Go binary with a server-rendered UI. v1 is one container on Unraid 7, with sign-in through Tailscale Serve identity headers. OIDC login (Pocket ID as the reference provider) comes after v1, before any wider release. The main job is viewing images and video in the web UI.

## Non-negotiable
- Read and follow `docs/security-invariants.md` (INV-01 … INV-16) on every task. Never weaken or bypass an invariant. If a task seems to need that, stop and ask.
- Threat model: `_bmad-output/initiative-shelf-v1/threat-model.md`. Product brief: `_bmad-output/initiative-shelf-v1/brief.md`.
- Every story that touches a threat row must include its negative tests as acceptance criteria.

## Stack (pending architecture doc)
- Go ≥ 1.25 (`os.Root` gained `Rename`, `MkdirAll` and `RemoveAll` in 1.25), `html/template` + small vanilla JS/htmx, TOML config, no database in v1.
- No new dependency without an ADR (INV-15).
