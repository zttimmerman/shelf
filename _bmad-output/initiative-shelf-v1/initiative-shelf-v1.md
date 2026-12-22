---
type: initiative
title: "Shelf v1 — secure, lightweight server file browser"
okrs: [OKR-1, OKR-2, OKR-3, OKR-4, OKR-5]
sources:
  - _bmad-output/initiative-shelf-v1/brief.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
companions:
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
risk: high
---

# Shelf v1 — secure, lightweight server file browser

## Description

Shelf v1 replaces the archived filebrowser on the author's Unraid 7 server: one container, sign-in through Tailscale Serve, and images and video viewable in the web UI without a download. It builds on the [PRD](prd-shelf-v1/prd-shelf-v1.md), the [architecture spine](arch-spine-shelf-v1/arch-spine-shelf-v1.md) and the [threat model](threat-model.md).

## Outcome

The author uses only Shelf for 30 days and removes filebrowser, with zero files lost or corrupted (OKR-1).

## OKRs

| ID | Measure | Baseline | Passable | Good | Excellent | How Measured | Owning Children |
| --- | --- | --- | --- | --- | --- | --- | --- |
| OKR-1 | Times the author goes back to filebrowser | Every use | 2 or fewer in 30 days | 0 in 30 days | 0 in 90 days | The author's tally, read on day 30 and day 90 | All |
| OKR-2 | Time from adding the container to viewing a file | Not measured | 30 min | 15 min | 5 min | Timed run of the setup guide, before release | E01, E05 |
| OKR-3 | Share of test files that open on phone and laptop without a full download, with working seeking | Not measured | 100% of JPEG, PNG, MP4 (H.264), MKV (H.264); 90% of MKV (HEVC) | Passable formats plus HEIC | Good, plus video that needs full conversion | Manual run of the test set, before release | E02, E03 |
| OKR-4 | Time from play to first frame, over Tailscale | Not measured | 5 s | 3 s | 1 s | Timed on the test set, before release | E02, E03 |
| OKR-5 | Time to list a folder of 1,000 files | Not measured | 2 s | 1 s | 0.3 s | Timed on the author's server, before release | E01 |

Counter-metrics: files lost or corrupted by Shelf stays at 0; server memory during MKV playback stays within the spine's limits (≤ 600 MB playing).

## Capabilities

| ID | Capability / Workstream | Owning Children | OKRs Moved |
| --- | --- | --- | --- |
| CAP-1 | Sign in with a listed Tailscale account and see only permitted folders | E01 | OKR-1, OKR-2 |
| CAP-2 | Browse, sort and search files | E01 | OKR-1, OKR-5 |
| CAP-3 | View images, video, audio and text the browser supports | E02 | OKR-1, OKR-3, OKR-4 |
| CAP-4 | Play MKV and show HEIC through the sandbox | E03 | OKR-1, OKR-3, OKR-4 |
| CAP-5 | Add, copy, organize and trash files | E04 | OKR-1 |
| CAP-6 | Install Shelf on Unraid 7 (container image in E01; setup guide and release readiness in E05) | E01, E05 | OKR-1, OKR-2 |

## Invariants

Every epic inherits [docs/security-invariants.md](../../docs/security-invariants.md) INV-01 … INV-16 as written; that file holds the full rules and checks.

- **INV-01 — Confined file access:** Shelf shall reach served files only through `internal/fsroot`.
- **INV-02 — No process execution:** Shelf shall contain no process-execution or plugin call.
- **INV-03 — Deny by default:** Every route shall declare its permission, and an account with no matching rule shall get no access.
- **INV-04 — Validated paths:** IF a client path is invalid, THEN Shelf shall reject it before it reaches `fsroot`.
- **INV-05 — Content off the app origin:** Shelf shall serve file bytes only from files-port routes with the content headers.
- **INV-06 — Strict app pages:** Shelf shall send the amended strict CSP on every app page and build HTML only with `html/template`.
- **INV-07 — CSRF:** IF a state-changing request lacks a valid CSRF token or a matching `Origin`, THEN Shelf shall refuse it.
- **INV-08 — Server-side sessions:** Shelf shall hold sessions server-side with a `__Host-` cookie, rotation and enforced timeouts.
- **INV-09 — Strict OIDC (post-v1):** Shelf shall validate OIDC logins strictly.
- **INV-10 — Trusted proxies:** IF identity headers arrive from an untrusted peer, THEN Shelf shall remove them before any handler runs.
- **INV-11 — Fail closed:** IF the config is missing an auth mode or is insecure, THEN Shelf shall refuse to start.
- **INV-12 — Bounded, atomic writes:** Shelf shall write uploads to a temp file, fsync, then rename, with limits on bytes received.
- **INV-13 — Audit:** Shelf shall write one append-only JSON audit line per sign-in event, download and change.
- **INV-14 — No leaked secrets:** Shelf shall keep cookies, tokens, link signatures and file contents out of logs and errors.
- **INV-15 — Minimal dependencies:** Shelf shall add a direct dependency only through an ADR and the `depguard` allowlist.
- **INV-16 — Signed share links (post-v1):** Shelf shall sign, scope and make read-only every share link.

## Done when

- The author has used only Shelf for 30 days and removed filebrowser, with zero files lost or corrupted (OKR-1 Passable or better).
- A timed run of the setup guide reaches a viewed file within 30 minutes (OKR-2 Passable).
- The test set on the author's iPhone and Mac meets OKR-3 and OKR-4 at Passable or better.
- A 1,000-file folder lists within 2 s on the author's server (OKR-5 Passable).
- Every v1 invariant has its automated check passing, and the E05 advisory suite blocks every attack.

## Boundaries

- Non-goal: OIDC login, share links, break-glass token, systemd install, full video conversion (later, v1.x).
- Non-goal: command runner, hooks, built-in passwords, launching external programs, archive extraction (never).
- Non-goal: other storage backends, sync clients, WebDAV.
- Touch point: Tailscale Serve — identity, HTTPS and two port mappings; configured by the operator, consumed by E01.
- Touch point: Unraid 7 — mounts and container template; configured by the operator, consumed by E01 and E05.

## References

- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
- security — docs/security-invariants.md

## Notes

- Decision: 2026-12-22 — the epic split is adopted verbatim from the PRD Epic map (E01–E05, in its order); no slicing questions.
- Decision: 2026-12-22 — the threat model's Remediation plan uses an older epic numbering (E1 Foundation … E6 Release). Threat rows are mapped to the PRD's E01–E05 in each epic file instead; the threat model is not edited here.
- Decision: 2026-12-22 — OKR-1 (full switch) is owned by all epics, as the PRD says; the author reads it on day 30 and day 90 after E05 ships.
