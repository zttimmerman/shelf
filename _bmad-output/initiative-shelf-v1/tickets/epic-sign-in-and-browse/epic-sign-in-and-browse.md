---
type: epic
title: "Sign in and browse"
parent: initiative-shelf-v1
covers: [CAP-1, CAP-2, CAP-6]
okrs: [OKR-1, OKR-2, OKR-5]
invariants: [INV-01, INV-02, INV-03, INV-04, INV-06, INV-07, INV-08, INV-10, INV-11, INV-13, INV-14, INV-15]
sources:
  - _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
companions:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
after: []
status: done
refined: true
risk: high
---

# Sign in and browse

## Description

The first epic of [Shelf v1](../../initiative-shelf-v1.md): a container on Unraid 7 where a listed account signs in through Tailscale Serve, then browses, sorts and searches only its permitted folders. Every later epic builds on its config, sign-in, sessions, authorization, `fsroot` confinement, audit log and container. It owns CAP-1, CAP-2 and the container image part of CAP-6 ([PRD Epic map](../../prd-shelf-v1/prd-shelf-v1.md#e01-sign-in-and-browse)).

## Outcome

The author adds the Shelf container on Unraid, signs in through Tailscale without typing anything, and lists a 1,000-file folder within 2 s, while an unlisted account is refused (OKR-2, OKR-5).

## OKRs

| ID | Measure | Baseline | Passable | Good | Excellent | How Measured | Owning Stories |
| --- | --- | --- | --- | --- | --- | --- | --- |
| OKR-1 | Times the author goes back to filebrowser | Every use | 2 or fewer in 30 days | 0 in 30 days | 0 in 90 days | The author's tally, read on day 30 and day 90 | 7 (first real install); read after E05 |
| OKR-2 | Time from adding the container to viewing a file | Not measured | 30 min | 15 min | 5 min | Timed run of the setup guide, before release (E05); E01 records an interim install time | 7 |
| OKR-5 | Time to list a folder of 1,000 files | Not measured | 2 s | 1 s | 0.3 s | Timed on the author's server, before release | 8 |

## Invariants

Binding as written in [docs/security-invariants.md](../../../../docs/security-invariants.md); this epic adds none.

- **INV-01 — Confined file access:** Shelf shall reach served files only through `internal/fsroot` on `os.Root`.
- **INV-02 — No process execution:** Shelf shall contain no `os/exec`, `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec` or `plugin` use.
- **INV-03 — Deny by default:** IF a route has no declared permission or public-allowlist entry, THEN the route-audit test shall fail.
- **INV-04 — Validated paths:** IF a client path is invalid, THEN Shelf shall reject it before it reaches `fsroot`.
- **INV-06 — Strict app pages:** Shelf shall send the amended INV-06 CSP on every app page.
- **INV-07 — CSRF:** IF a state-changing request lacks a valid CSRF token or a port-matching `Origin`, THEN Shelf shall refuse it.
- **INV-08 — Server-side sessions:** Shelf shall issue 256-bit session IDs in a `__Host-` cookie with `HttpOnly; Secure; SameSite=Lax; Path=/`.
- **INV-10 — Trusted proxies:** IF identity or `X-Forwarded-*` headers arrive from a peer outside `trusted_proxies`, THEN Shelf shall remove them.
- **INV-11 — Fail closed:** IF the config is missing an auth mode or holds an insecure combination, THEN Shelf shall refuse to start.
- **INV-13 — Audit:** Shelf shall write one append-only JSON line per sign-in event.
- **INV-14 — No leaked secrets:** Shelf shall keep cookies, tokens and file contents out of logs and client errors.
- **INV-15 — Minimal dependencies:** Shelf shall add a direct dependency only through an accepted ADR and the `depguard` allowlist.

Threat rows this epic owns, with negative tests in the stories: S1, S4, S5, S7, T1, T2, T3 (middleware only), T5 (dependency pins and the vendored htmx checksum only), R2, I1, I3, I4, I5, D2, E1, E2, E3.

## Requirements

Decisions owned by E01 (spine, [Explicitly deferred decisions](../../arch-spine-shelf-v1/arch-spine-shelf-v1.md#explicitly-deferred-decisions)):

- **E01-REQ-01 — TOML parser ADR:** The TOML parser shall enter the `depguard` allowlist only after the author accepts its INV-15 ADR.
- **E01-REQ-02 — htmx pin:** Shelf shall serve one vendored htmx version that an accepted ADR names and a build check verifies by checksum.
- **E01-REQ-03 — Development identity stand-in:** The development stack shall supply identity headers through a stand-in that an accepted ADR defines and production builds exclude.
- **E01-REQ-04 — Landlock decision:** An ADR the author accepts shall state, from a test on the author's Unraid kernel, whether Landlock is required or best-effort.
- **E01-REQ-05 — Audit rotation:** An ADR the author accepts shall set the audit log's rotation and retention.

Startup and config (AD-2, conventions):

- **E01-REQ-06 — Refuse unsafe config:** IF the config holds an unknown key, lacks `host` or the files port, or names an undefined group or folder, THEN Shelf shall not start.
- **E01-REQ-07 — Two local listeners:** WHEN Shelf starts with a valid config, Shelf shall listen for the app and the files port on container localhost only.
- **E01-REQ-08 — Files port holds no session routes:** The files listener shall ignore cookies and identity headers and answer 404 to every route without a viewing link.
- **E01-REQ-09 — Read-only mode:** WHILE `read_only = true`, Shelf shall register no change route.
- **E01-REQ-10 — Server timeouts:** Shelf shall set read-header, read, write and idle timeouts and a header size limit on both listeners.
- **E01-REQ-11 — Startup time:** WHEN Shelf starts, Shelf shall have both listeners ready within 2 s.
- **E01-REQ-42 — Config not writable by others:** IF `/config/shelf.toml` is group- or world-writable, THEN Shelf shall refuse to start and log the fix.
- **E01-REQ-12 (OKR-5) — Request log:** WHEN Shelf finishes a request, Shelf shall log one JSON line with request ID, route, status and duration.
- **E01-REQ-44 — Pinned strict parser:** Shelf shall decode its config only through go-toml v2.4.3 with unknown fields disallowed, as the TOML parser ADR sets.
- **E01-REQ-45 — Pinned htmx served locally:** Shelf shall serve the htmx ADR's pinned file from `/static` only, with that ADR's `htmx-config` settings on every app page.
- **E01-REQ-46 — App port:** Shelf shall build the app origin from `host` and an optional `app_port`, default 443, distinct from `files_port` and the listener port key.
- **E01-REQ-47 — Release build:** Shelf's release build shall use `CGO_ENABLED=0`, `GOWORK=off`, `-trimpath` and `-ldflags="-s -w"`, with no build tags.
- **E01-REQ-48 — Own config warned:** IF `/config/shelf.toml` is owned by Shelf's effective uid, THEN Shelf shall log one startup warning and start.

Sign-in (CAP-1, AD-3, AD-5):

- **E01-REQ-13 — Listed account signs in:** WHEN a trusted-proxy request names a login listed in a configured group, Shelf shall create a server-side session for it.
- **E01-REQ-14 — Unlisted account refused:** IF the identity header names a login in no configured group, THEN Shelf shall refuse the request with a generic error.
- **E01-REQ-15 — Missing identity refused:** IF an app request carries no identity header after proxy filtering, THEN Shelf shall refuse the request with a generic error.
- **E01-REQ-16 — Identity change refused:** IF a request's identity differs from its session's account, THEN Shelf shall refuse that session.
- **E01-REQ-17 — New session ID:** WHEN Shelf creates a session, Shelf shall issue a new session ID and ignore any session ID the request carried.
- **E01-REQ-18 — Session limits:** Shelf shall end a session after 1 hour without activity or 12 hours after creation.
- **E01-REQ-19 — Permitted folders only:** WHEN a signed-in account opens the home page, Shelf shall list only the named folders its groups' rules grant.
- **E01-REQ-20 — Unpermitted folder looks absent:** IF an account requests a named folder its rules do not grant, THEN Shelf shall answer 404.
- **E01-REQ-21 — Sign-in audit:** WHEN Shelf creates a session or refuses an identity, Shelf shall write one audit entry with timestamp, request ID, login, source IP, action and result.
- **E01-REQ-22 — Generic errors:** IF a request fails, THEN Shelf shall show a short message with the request ID and log the details server-side.
- **E01-REQ-49 — Identity stand-in:** The dev stack's stand-in shall be a standard-library proxy in its own module that sets identity headers only from its settings.
- **E01-REQ-50 — Release exclusion checks:** IF a release build could link, hold or enable the stand-in, THEN the stand-in ADR's exclusion checks shall fail CI.
- **E01-REQ-51 — Audit rotation:** Shelf shall rotate the audit log before it passes 10 MiB and keep the newest 9 rotated files, as the audit rotation ADR sets.
- **E01-REQ-52 — Audit fails open:** IF the audit file cannot be written, THEN Shelf shall keep the stdout copy as the record, failing the action only if both fail.
- **E01-REQ-53 — Single audit writer:** IF another process holds the audit lock, THEN Shelf shall start with file auditing off and leave the audit files untouched.

Browse and sort (CAP-2):

- **E01-REQ-23 — List a folder:** WHEN a permitted account opens `/browse/{folder}/{path…}`, Shelf shall list that directory's entries with name, type, size and modified time.
- **E01-REQ-24 — Sort:** WHEN the account chooses a sort key and direction, Shelf shall return the listing sorted on the server.
- **E01-REQ-25 — Reject bad paths:** IF a request path is invalid UTF-8, holds NUL or backslash, is absolute or has a `..` component, THEN Shelf shall reject it unchanged.
- **E01-REQ-26 — No escape through links:** IF a path resolves outside its named folder, THEN `fsroot` shall refuse it.
- **E01-REQ-27 — Landlock at startup:** WHEN Shelf starts, Shelf shall run the Landlock self-test and apply the outcome the Landlock ADR sets.
- **E01-REQ-28 (OKR-5) — Listing time:** WHEN the author lists a 1,000-file folder on their server, Shelf shall return the page within 2 s.

Search (CAP-2):

- **E01-REQ-29 — Search names:** WHEN a permitted account searches a named folder, Shelf shall return entries in it and its subfolders whose names contain the query.
- **E01-REQ-30 — Search stays inside:** Shelf shall return search results only from inside the searched named folder, never through a link leaving it.
- **E01-REQ-31 — Search stops on disconnect:** IF the client disconnects during a search, THEN Shelf shall stop the walk.
- **E01-REQ-43 — Search bounds:** IF a search reaches 500 results or 10 s of walking, THEN Shelf shall stop it and say the results are partial.
- **E01-REQ-32 — Search time:** WHEN a search over a large folder exceeds 2 s on the author's server, the story shall record it for the walk-or-index decision.

Container on Unraid 7 (CAP-6, AD-2, limits):

- **E01-REQ-33 — One container, two processes:** The image shall run `tailscaled` unprivileged in userspace mode and Shelf as a non-root user under one small init.
- **E01-REQ-34 — Exit together:** IF `tailscaled` or Shelf exits, THEN the container shall exit.
- **E01-REQ-35 — Serve mapping:** The install notes shall map Tailscale Serve HTTPS 443 to the app listener and 8443 to the files listener.
- **E01-REQ-36 — No side door:** IF another container on the server's Docker networks connects to Shelf's listeners, THEN the connection shall fail.
- **E01-REQ-37 — Image size:** The container image shall be 150 MB or smaller, unpacked. (Amended by the author, 2026-12-25: the first limit, 60 MB, did not count Tailscale.)
- **E01-REQ-38 — Idle memory:** WHILE nothing plays, Shelf shall use 100 MB of memory or less.
- **E01-REQ-39 — Unraid template:** The Unraid template shall mount `/config` read-write and one `/data/{folder}` per named folder, read-only unless a rule grants modify.
- **E01-REQ-40 — Development stack:** The docker-compose development stack shall start Shelf with the identity stand-in and sample folders.
- **E01-REQ-41 (OKR-2) — Interim install time:** WHEN the author first installs Shelf on Unraid, the story shall record minutes from adding the container to seeing the folder list.
- **E01-REQ-54 — Image holds no stand-in:** IF the production image or its Shelf binary holds stand-in files, strings or settings, THEN the exclusion checks shall fail CI.
- **E01-REQ-55 — `/config` split:** The container shall keep `shelf.toml` unwritable by Shelf, Shelf's writes in its state subfolder, and Tailscale's state in its own subfolder.
- **E01-REQ-56 (R2) — Audit copy notes:** The install notes shall name the off-box audit copy and the Docker log settings that can drop stdout audit lines.
- **E01-REQ-57 — Unraid Tailscale check:** WHEN the author first installs Shelf, the story shall record whether Unraid 7's per-container Tailscale integration can serve both ports.

## Story Coverage Matrix

| Story | Chunky Vertical Slice | Requirements Covered | Binding Invariants | OKRs Moved |
| --- | --- | --- | --- | --- |
| **1** | Dependency ADRs: TOML parser and pinned htmx | E01-REQ-01, E01-REQ-02 | INV-15 | — |
| **2** | ADR: development identity stand-in | E01-REQ-03 | INV-10, INV-11, INV-15 | — |
| **3** | Landlock tested on the author's Unraid kernel, decided by ADR | E01-REQ-04 | INV-01 | — |
| **4** | ADR: audit log rotation and retention | E01-REQ-05 | INV-13 | — |
| **10** | CI gates and pinned dependencies guard every build | E01-REQ-44 (pins), E01-REQ-45, E01-REQ-47 | INV-01, INV-02, INV-06, INV-15 | — |
| **5** | Shelf starts only from a safe config, with both listeners, CSRF and the route audit | E01-REQ-06 … E01-REQ-12, E01-REQ-42, E01-REQ-44 (strict decode), E01-REQ-46, E01-REQ-48 | INV-03, INV-06, INV-07, INV-10, INV-11, INV-14 | OKR-5 |
| **11** | The dev stack signs in through an identity stand-in that production never holds | E01-REQ-40, E01-REQ-49, E01-REQ-50 | INV-02, INV-10, INV-11, INV-15 | — |
| **12** | Shelf keeps a rotating audit log that survives failures | E01-REQ-21 (file rules), E01-REQ-51 … E01-REQ-53 | INV-01, INV-13, INV-14 | — |
| **6** | A listed account signs in and sees only its permitted folders, in the dev stack | E01-REQ-13 … E01-REQ-22 (E01-REQ-21's events), E01-REQ-52 (guard at sign-in) | INV-03, INV-06, INV-08, INV-10, INV-13, INV-14 | — |
| **7** | Shelf runs as one container on the author's Unraid 7 server | E01-REQ-33 … E01-REQ-39, E01-REQ-41, E01-REQ-54 … E01-REQ-57 | INV-02, INV-10, INV-11 | OKR-1, OKR-2 |
| **8** | Browse and sort a permitted folder, confined by `fsroot` | E01-REQ-23 … E01-REQ-28 | INV-01, INV-03, INV-04, INV-06 | OKR-5 |
| **9** | Search file names across a folder and its subfolders | E01-REQ-29 … E01-REQ-32, E01-REQ-43 | INV-01, INV-03, INV-04 | OKR-5 |

## Done when

- On the author's Unraid 7 server, an unlisted Tailscale account is refused and a listed one sees only its permitted folders (PRD check for E01).
- A 1,000-file folder lists within 2 s on the author's server (OKR-5 Passable), timed from the request log.
- The negative tests for S1, S4, S5, S7, T1, T2, T3, T5 (pins only), R2, I1, I3, I4, I5, D2, E1, E2 and E3 run on every build and pass.
- The route-audit test, `forbidigo`, `depguard`, `govulncheck` and `gosec` gates pass in CI.
- The five E01 ADRs (TOML parser, htmx pin, identity stand-in, Landlock, audit rotation) are accepted by the author.
- The image meets the spine's limits: ≤ 150 MB unpacked, ≤ 100 MB idle memory, ≤ 2 s to listeners ready; an interim install time is recorded (OKR-2).

## Boundaries

- Non-goal: thumbnails, the detailed view and viewing links (E02). The files listener starts here but serves no file bytes.
- Non-goal: downloads, uploads and every other change route (E04). E01 builds the CSRF middleware and route audit, not change routes.
- Non-goal: the setup guide and signed, reproducible release images with an SBOM (T5, E05). E01 ships install notes only.
- Non-goal: OIDC login, logout, break-glass token, login rate limiting (post-v1).
- Touch point: Tailscale Serve — identity headers and two port mappings; configured by the operator; owner: epic-sign-in-and-browse (install notes).
- Touch point: Unraid 7 — mounts and the container template; owner: epic-sign-in-and-browse (template), epic-replace-filebrowser (setup guide).

## References

- parent — _bmad-output/initiative-shelf-v1/initiative-shelf-v1.md, section Capabilities
- prd — _bmad-output/initiative-shelf-v1/prd-shelf-v1/prd-shelf-v1.md, section Epic map (E01)
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3, AD-5, Consistency conventions, Structural seed and operations, Explicitly deferred decisions)
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
- decision — _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)
- security — docs/security-invariants.md

## Notes

- Decision: 2026-12-22 — no epic PRD: the initiative PRD, the final spine and two ADRs settle how E01 works, and stakes are personal (one user).
- Decision: 2026-12-22 — no UX run for E01 at personal stakes. Builders keep pages plain, server-rendered and usable on a phone (brief); layout is the builder's call.
- Decision: 2026-12-22 — no `arch-epic` for E01. The three E01 contracts the spine plans (config schema, route registry and permission names, audit entry format) are written as docs by the story that first builds each: 5 (config, routes), 6 (audit entry).
- Decision: 2026-12-22 — the user asked for early decision stories (1–4) for the TOML ADR and the E01 deferred decisions. They run in parallel and gate the build stories that use them.
- Decision: 2026-12-22 — startup and config (5) is split from sign-in (6): different failure domains (INV-11 fail-closed vs. S1 identity), and one story would not fit one review.
- Decision: 2026-12-22 — the container (7) runs before browse (8) so AD-2's unchecked parts (sign-in, certificates, two Serve ports on Unraid) are proved early, and so 8 can time OKR-5 on the real server.
- Decision: 2026-12-22 — search walks on each request; an index is considered only if E01-REQ-32 records a miss (spine deferred decision).
- Parked: OKR-1 (full switch) is read by the author on day 30 and day 90 after E05 ships (UJ-3); E01 makes no measurement for it, and story 7's first real install is its earliest enabler.
- Decision: 2026-12-22 — the author accepted Sofia's recommendations on the open assumptions:
  - v1 has no logout route: with Tailscale, the next request signs in again silently (AD-5). Logout audit waits for OIDC.
  - v1 has no login endpoint to rate-limit (D4): sign-in has no credential to guess. Rate limiting waits for OIDC.
  - The v1 config holds no secrets, so INV-14's group- or world-readable refusal lands with the first secret. Story 5 builds the permission check now and refuses a group- or world-writable config, because whoever can write it can grant themselves access (E01-REQ-42).
  - Sort keys are name, size and modified time, each ascending or descending, folders first; default name ascending.
  - Search matches names case-insensitively, stops at 500 results or 10 s of walking, and says when it stopped early (E01-REQ-43).
  - No UX run and no `arch-epic` for E01; signed, reproducible release images stay in E05.
- Decision: 2026-12-23 — stories 5, 6 and 7 refined from the follow-ups of the five E01 ADRs (E01-REQ-44 … E01-REQ-57); each ADR obligation lands in one story. The author approved them with the changes below.
- Decision: 2026-12-23 — the author split story 5 into 10 (CI gates and supply chain) then 5 (config, listeners, CSRF, route audit), and story 6 into 11 (stand-in, dev stack, exclusion checks), 12 (audit writer) then 6 (sign-in, sessions, folder rules). Build order: 10, 5, 11, 12, 6, 7, 8, 9. The ADRs' mentions of stories 1.5 and 1.6 now map to these. The audit entry format doc moves from story 6 to story 12; the release build command doc is story 10's.
- Decision: 2026-12-23 — the author accepted `-s -w` in story 10's release build command (E01-REQ-47) and the key name `app_listen_port` (E01-REQ-46).
- Decision: 2026-12-23 — the author settled the audit folder conflict: it moves into Shelf's state directory (`<state dir>/audit/`, for example `/config/state/audit/`), so Shelf has one writable area and needs no extra Landlock rule. The audit rotation ADR's Status carries the dated path amendment (E01-REQ-51, E01-REQ-55).
- Decision: 2026-12-29 — the author closed this epic and its 12 stories, on the [retrospective](epic-sign-in-and-browse-retrospective.md)'s closure check (accepted with open items, 2026-12-28). Still open, and waived for this epic only: a timed install (OKR-2, in E05) and the Unraid Tailscale check (E01-REQ-57). Its other open items stay in the retrospective.
