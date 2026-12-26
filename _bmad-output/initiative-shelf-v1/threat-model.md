---
title: "Shelf — Threat Model (design-time)"
template: security-review
version: 1.4.3
status: draft
created: "2026-12-05"
updated: "2026-12-25"
methods: [STRIDE]
---

# Shelf — Threat Model (design-time)

> There is no code yet, so every row is **unverified**: each one names the planned control, the invariant that enforces it (`docs/security-invariants.md`), and the check that will move it to `pass`. The Architect should revisit this after the architecture document and again before v1 ships.
>
> **v1 scope (2026-12-21):** sign-in is through Tailscale. OIDC, share links and the break-glass token come after v1, so rows marked *post-v1* apply when those features are built.

## Table of Contents

- Scope and system
- Assets, actors and trust boundaries
- Architecture and data flows
- Key request flows
- Findings (STRIDE)
- Risk decisions
- Remediation plan
- Open questions

## Scope and system

**In scope:** the Shelf binary (HTTP server, auth, authorization, filesystem layer, share links, audit log), its config file, its deployment hardening (container image, Landlock where available; systemd unit post-v1), the sandboxed ffmpeg module and its build and release pipeline.

**Out of scope, but assumed:** Tailscale (identity, access rules, and TLS through Serve), and host OS patching. Post-v1, also the OIDC provider and any separate reverse proxy. Each is a dependency whose compromise we note but don't mitigate inside Shelf.

**Standard:** STRIDE per component, plus OWASP Top 10 categories where relevant (A01 access control, A03 injection, A05 misconfiguration, A07 authentication failures, A08 integrity).

## Assets, actors and trust boundaries

**Assets, by priority**
1. Host integrity: no code execution and no access outside the configured roots.
2. Confidentiality of files inside the roots, beyond each user's permissions.
3. Integrity and availability of files inside the roots (no unauthorized writes or deletes, no corrupted partial uploads).
4. Session and share-link secrets (session store, HMAC key, OIDC client secret).
5. The audit log's integrity.

**Actors**
- **A1 Unauthenticated user**: in v1, anyone who can reach Shelf on the tailnet or the server's Docker networks without a listed account. Post-v1, also internet users who can reach the login, the OIDC callback and share links.
- **A2 Authenticated, low-privilege user**: tries to read or write outside their roots or perms, or attack other users (stored XSS through uploads).
- **A3 Share-link holder**: tries to widen the link (other paths, write, no expiry).
- **A4 Malicious file content**: uploaded or already on disk, such as HTML/SVG with script, symlinks, hard links, huge files, odd names.
- **A5 Compromised or misconfigured identity source** (Tailscale account or Serve proxy in v1; IdP post-v1): forges identity or group claims.
- **A6 Supply chain**: a malicious dependency or a tampered release artifact.
- **A7 Local user on the host** with shell access who can plant symlinks or hard links inside a root.

**Trust boundaries**
- **TB1** Browser ↔ Tailscale Serve (tailnet; TLS)
- **TB2** Tailscale Serve ↔ Shelf (localhost only; identity headers trusted only here)
- **TB3** Shelf ↔ IdP (back-channel token exchange; JWKS), *post-v1*
- **TB4** Shelf process ↔ filesystem (`os.Root` + Landlock)
- **TB5** App origin ↔ content origin (user bytes never run on the app origin)
- **TB6** Shelf process ↔ ffmpeg WebAssembly sandbox (untrusted media is parsed only inside it)

## Architecture and data flows

```mermaid
flowchart LR
  B[Browser] -- TLS --> P[Tailscale Serve]
  P -- app origin --> S[Shelf HTTP]
  P -- content origin --> S
  S -. post-v1: OIDC code + PKCE .-> I[Pocket ID]
  S -- one file at a time --> W[ffmpeg WASM sandbox]
  S --> A[AuthZ: group → root/perm rules]
  A --> F[internal/fsroot<br/>os.Root per root]
  F -- Landlock-restricted --> D[(Served roots)]
  S --> L[(Audit log JSONL)]
  S --> K[(Session store + HMAC key)]
```

## Key request flows

**Sign-in (Tailscale, v1).**
1. Browser → Tailscale Serve, over the tailnet.
2. Serve removes any client-supplied identity headers, adds the caller's Tailscale login, and forwards to Shelf on localhost.
3. Shelf checks that the TCP peer is the trusted proxy; otherwise it drops the headers (INV-10).
4. Shelf looks up the login in its configured account list. A missing header or unlisted account is refused.
5. Shelf creates a new session ID and sets the cookie. If the Tailscale login on a later request differs from the session's, the session is refused.

**Login (OIDC), post-v1.**
1. Browser → `/login`.
2. Shelf creates `state`, `nonce` and a PKCE verifier, stored server-side and bound to a pre-session cookie.
3. Redirect to the IdP.
4. Passkey login at the IdP.
5. Redirect back to `/oidc/callback?code&state`.
6. Shelf checks `state` and exchanges the code with the PKCE verifier over the back channel.
7. Shelf verifies the ID token (signature via JWKS, `iss`, `aud`, `exp`, `nonce`, alg allowlist).
8. Shelf extracts `sub`, `email` and `groups`, discards the tokens, creates a new session ID and sets the cookie.

**File read.**
1. Session lookup.
2. Route permission check.
3. Request path validated (INV-04).
4. Resolve the named root and check the group rule.
5. `fsroot.Open`.
6. Stream to the client with attachment headers on the content origin (INV-05).
7. Write an audit entry for downloads.

**Upload.**
1. Session, permission and CSRF checks.
2. Chunked upload into a temp file inside the target root, with size limits enforced.
3. fsync, then rename to the final name (INV-12).
4. Audit entry.

## Findings (STRIDE)

Status for every row: **unverified** (design-time). "Check" is what turns it into `pass`.

### Spoofing

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| S1 | Forged Tailscale identity headers sent directly to Shelf, for example from another container, or from a tailnet device through `tailscaled`, which in userspace mode forwards every port that Serve does not handle to `127.0.0.1`. **The main sign-in risk in v1.** | Listen on loopback only, behind Tailscale Serve, and at `127.0.0.2`, where `tailscaled` never forwards; trust headers only from configured proxy addresses and strip them otherwise; recommend a tailnet policy that allows only ports 443 and 8443 | INV-10 | Integration tests: header from an untrusted IP is ignored; the ports are unreachable from another container and on `127.0.0.1` (`check-image.sh`) |
| S2 | *Post-v1.* OIDC login CSRF or code injection | `state` + `nonce` + PKCE S256, single use | INV-09 | Negative test matrix |
| S3 | *Post-v1.* Forged or confused ID token (alg `none`, HS256 with public key, wrong `aud`) | go-oidc verifier, alg allowlist, `aud` = our client ID | INV-09 | Negative test matrix |
| S4 | Session fixation | New session ID on login; pre-session cookie discarded | INV-08 | Test: session ID changes across login |
| S5 | Default or weak credentials | No local passwords; refuses to start without an auth mode | INV-11 | Startup test |
| S6 | *Post-v1.* Share-link forgery | HMAC-SHA256 over (root, path, perm, expiry, key epoch); constant-time compare | INV-16 | Unit + fuzz tests |
| S7 | A tailnet user who isn't listed, a device shared in from another tailnet, or a tagged device with no identity header gets in | Only listed accounts are admitted; a missing identity is refused | INV-03 | AuthZ tests for each case |

### Tampering

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| T1 | Path traversal (`..`, absolute, encoded, NUL) | Request-layer validation **and** `os.Root` confinement | INV-01, INV-04 | Attack corpus + fuzz tests |
| T2 | Symlink escape (pre-planted by A7, or raced) | `os.Root` refuses to resolve outside the root; Landlock as a second layer | INV-01 | Symlink and race tests |
| T3 | CSRF on mutations | Synchronizer token + `Origin` check; `SameSite=Lax`; GET has no side effects | INV-07 | Route audit test + negative tests |
| T4 | Partial or corrupt writes, overwrite races | Temp file + fsync + rename in the same directory; explicit overwrite flag | INV-12 | Upload interruption tests |
| T5 | Tampered release binary, or a tampered dependency or vendored file built into it | Reproducible builds, cosign signatures, SBOM; each dependency pinned by an accepted ADR (`go.sum`, `depguard` allowlist), vendored files pinned by checksum | INV-15 | Release pipeline verification; `depguard`, `govulncheck`, vendored-file checksum test |

### Repudiation

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| R1 | A user denies deleting or overwriting files | Audit entry for every mutation, auth event and share creation, with `sub`, IP and request ID | INV-13 | Route audit test asserts each mutating route logs |
| R2 | Audit log tampering by the app user | Append-only open; every entry also on stdout (Docker log, outside the app user's reach); off-box copy through appdata backups, optional remote syslog ([audit rotation ADR](decision-record-audit-rotation/decision-record-audit-rotation.md)) | INV-13 | Story 6 audit tests + story 7 install notes |

### Information disclosure

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| I1 | Reading outside a user's roots or perms | Deny-by-default rules; root chosen by name from rules, never from a client path | INV-03 | Route permission audit + authZ tests |
| I2 | Stored XSS via uploaded HTML/SVG stealing sessions | Content origin + `Content-Disposition: attachment` + `nosniff` + `CSP: sandbox` | INV-05 | Header tests on every content route |
| I3 | XSS in app pages via filenames | `html/template` only, strict CSP, no inline script | INV-06 | Lint ban on `text/template` for HTML; CSP header test |
| I4 | Secrets in logs, errors or URLs | No tokens/cookies in logs; generic client errors; share token in the path, never logged in full | INV-14 | Log-scrubbing test |
| I5 | Directory listing reveals more than allowed | Listing goes through the same authZ and `fsroot` as reads | INV-01, INV-03 | AuthZ tests |
| I6 | *Post-v1.* OIDC tokens leaked to the browser | Tokens discarded after the callback; server-side session only | INV-08 | Response inspection test |

### Denial of service

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| D1 | Disk exhaustion via uploads | Per-request and per-root size limits; optional free-space floor | INV-12 | Limit tests |
| D2 | Slowloris / connection exhaustion | Server timeouts (read-header, read, write, idle); `MaxHeaderBytes` | — | Config test |
| D3 | *Post-v1.* Zip-download bombs (huge folders) | Streaming with an entry/byte cap; cancel on client disconnect | — | Test |
| D4 | Login flood | Rate limit `/login` and the callback per IP | INV-11 | Test |
| D5 | A crafted or huge media file exhausts CPU or memory during thumbnailing, repackaging or conversion | Limits on dimensions, memory, run time and concurrent jobs; cancel on client disconnect | — | Limit tests with malicious samples |

### Elevation of privilege

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| E1 | Remote code execution via a command feature | No such feature; `os/exec` banned | INV-02 | `depguard`/`forbidigo` in CI |
| E2 | A bug in Shelf leads to host compromise | Unprivileged user, systemd sandboxing, Landlock limited to roots + config + state dir | — | `systemd-analyze security` score; Landlock self-test at startup |
| E3 | Group-claim manipulation at the IdP (A5) | Our config owns the group→perm map; unknown groups get nothing | INV-03 | AuthZ tests |
| E4 | *Post-v1.* Share link widened to write or other paths | Links are read-only and bound to one path, which the HMAC covers | INV-16 | Unit tests |
| E5 | A malicious media file exploits ffmpeg | ffmpeg runs only as WebAssembly inside Shelf, with no filesystem or network access and only the current file's bytes; fresh instance per job | INV-02 | Sandbox test: the module cannot open files or sockets; malicious sample corpus |

## Risk decisions

| Risk | Decision | Revisit |
|---|---|---|
| Hard links planted inside a root by a local shell user (A7) can expose a file's content even if the original is outside the root. `os.Root` can't detect this. | Accept for v1; document that roots must not be writable by untrusted local users. | Before v1 release |
| Bind mounts or other mount points inside a root are followed. | Accept; document. Landlock rules still bound access. | Before v1 release |
| In v1, anyone using an unlocked device signed in to a listed Tailscale account has that account's access. | Accept for v1; document device locking and Tailscale key expiry. | Before v1 release |
| *Post-v1.* A compromised IdP (A5) can sign in as anyone in an allowed group. | Accept (inherent to delegated authentication); recommend keeping the IdP private and updated, plus an optional `sub` allowlist per rule. | Architecture phase |
| Landlock unavailable (kernel < 5.13, not enabled, or non-Linux). A check on 2026-12-20 found it unavailable inside a container on the target Unraid server (kernel 6.12.54). | Run in best-effort mode with a loud startup warning; `os.Root` is still the main control. On Unraid, mount only the folders Shelf serves. | Architecture phase |

## Remediation plan

Every row above becomes acceptance criteria on the stories that implement it. Owners are assigned at sprint planning.

| Area | Epic |
|---|---|
| T1, T2, I5, E1, E2 | E1 Foundation & confinement |
| S1, S4, S5, S7, T3, D4, E3 | E2 Auth |
| I1, I2, I3, D5, E5 | E3 Browse & view |
| T4, D1, R1 | E4 Upload & mutate |
| R2 | E5 Audit |
| T5 | E6 Release |
| S2, S3, S6, I6, E4, D3 (zip download) | Post-v1 |

## Open questions

- **Decided (2026-12-20):** a separate content origin is needed for in-browser viewing. **Amended (2026-12-22):** it is required; Shelf refuses to start without it, so no download-only fallback serves bytes from the app origin.
- **Decided (2026-12-22):** the content origin is a second port on the same Tailscale device ([AD-2](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files)). Cookies ignore ports and the two ports are same-site, so `SameSite` does not separate them: the content port ignores cookies and identity headers, and the INV-07 `Origin` check compares scheme, host and port.
- **Decided (2026-12-22):** viewing links are HMAC-signed, scoped to one file and its derived outputs, read-only, and valid only while the session that made them is active ([viewing links ADR](decision-record-viewing-links/decision-record-viewing-links.md)). INV-03 now covers the files port.
- **Decided (2026-12-22):** groups are defined in Shelf's config and every rule names a group, even a group of one, so INV-03 holds as written ([AD-3](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-3--groups-are-defined-in-shelfs-config)).
- Session store: in-memory (logout on restart) or a small file-backed store? (Architect.)
- **Answered (2026-12-05), post-v1:** Pocket ID supports RP-initiated logout and, since v2.17.0, back-channel logout.
- Minimum supported kernel or distro for Landlock enforcement? The first target, Unraid 7, doesn't provide it in containers. (Architect.)
- **Decided (2026-12-21):** downloads are audited in v1. The log therefore also records the author's own activity.
