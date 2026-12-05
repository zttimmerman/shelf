---
title: "Shelf — Threat Model (design-time)"
template: security-review
version: 1.3.0
status: draft
created: "2026-12-05"
updated: "2026-12-05"
methods: [STRIDE]
---

# Shelf — Threat Model (design-time)

> There is no code yet, so every row is **unverified**: each one names the planned control, the invariant that enforces it (`docs/security-invariants.md`), and the check that will move it to `pass`. The Architect should revisit this after the architecture document and again before v1 ships.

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

**In scope:** the Shelf binary (HTTP server, auth, authorization, filesystem layer, share links, audit log), its config file, its deployment hardening (systemd unit, Landlock, container image) and its build and release pipeline.

**Out of scope, but assumed:** the identity provider (Pocket ID or another OIDC provider), the reverse proxy and TLS termination (Caddy or Traefik), and host OS patching. Each is a dependency whose compromise we note but don't mitigate inside Shelf.

**Standard:** STRIDE per component, plus OWASP Top 10 categories where relevant (A01 access control, A03 injection, A05 misconfiguration, A07 authentication failures, A08 integrity).

## Assets, actors and trust boundaries

**Assets, by priority**
1. Host integrity: no code execution and no access outside the configured roots.
2. Confidentiality of files inside the roots, beyond each user's permissions.
3. Integrity and availability of files inside the roots (no unauthorized writes or deletes, no corrupted partial uploads).
4. Session and share-link secrets (session store, HMAC key, OIDC client secret).
5. The audit log's integrity.

**Actors**
- **A1 Unauthenticated internet user**: can reach the login, the OIDC callback, share links and static assets.
- **A2 Authenticated, low-privilege user**: tries to read or write outside their roots or perms, or attack other users (stored XSS through uploads).
- **A3 Share-link holder**: tries to widen the link (other paths, write, no expiry).
- **A4 Malicious file content**: uploaded or already on disk, such as HTML/SVG with script, symlinks, hard links, huge files, odd names.
- **A5 Compromised or misconfigured IdP or proxy**: forges identity or group claims.
- **A6 Supply chain**: a malicious dependency or a tampered release artifact.
- **A7 Local user on the host** with shell access who can plant symlinks or hard links inside a root.

**Trust boundaries**
- **TB1** Browser ↔ reverse proxy (internet; TLS)
- **TB2** Proxy ↔ Shelf (localhost or private network; forward-auth headers trusted only here)
- **TB3** Shelf ↔ IdP (back-channel token exchange; JWKS)
- **TB4** Shelf process ↔ filesystem (`os.Root` + Landlock)
- **TB5** App origin ↔ content origin (user bytes never run on the app origin)

## Architecture and data flows

```mermaid
flowchart LR
  B[Browser] -- TLS --> P[Caddy / Traefik]
  P -- app origin --> S[Shelf HTTP]
  P -- content origin --> S
  S -- OIDC code + PKCE --> I[Pocket ID]
  S --> A[AuthZ: group → root/perm rules]
  A --> F[internal/fsroot<br/>os.Root per root]
  F -- Landlock-restricted --> D[(Served roots)]
  S --> L[(Audit log JSONL)]
  S --> K[(Session store + HMAC key)]
```

## Key request flows

**Login (OIDC).**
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
7. Write an audit entry for downloads, if enabled.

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
| S1 | Forged identity via forward-auth headers sent directly to Shelf | Trust headers only from configured proxy CIDRs; strip them otherwise | INV-10 | Integration test: header from an untrusted IP is ignored |
| S2 | OIDC login CSRF or code injection | `state` + `nonce` + PKCE S256, single use | INV-09 | Negative test matrix |
| S3 | Forged or confused ID token (alg `none`, HS256 with public key, wrong `aud`) | go-oidc verifier, alg allowlist, `aud` = our client ID | INV-09 | Negative test matrix |
| S4 | Session fixation | New session ID on login; pre-session cookie discarded | INV-08 | Test: session ID changes across login |
| S5 | Default or weak credentials | No local passwords; refuses to start without an auth mode | INV-11 | Startup test |
| S6 | Share-link forgery | HMAC-SHA256 over (root, path, perm, expiry, key epoch); constant-time compare | INV-16 | Unit + fuzz tests |

### Tampering

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| T1 | Path traversal (`..`, absolute, encoded, NUL) | Request-layer validation **and** `os.Root` confinement | INV-01, INV-04 | Attack corpus + fuzz tests |
| T2 | Symlink escape (pre-planted by A7, or raced) | `os.Root` refuses to resolve outside the root; Landlock as a second layer | INV-01 | Symlink and race tests |
| T3 | CSRF on mutations | Synchronizer token + `Origin` check; `SameSite=Lax`; GET has no side effects | INV-07 | Route audit test + negative tests |
| T4 | Partial or corrupt writes, overwrite races | Temp file + fsync + rename in the same directory; explicit overwrite flag | INV-12 | Upload interruption tests |
| T5 | Tampered release binary | Reproducible builds, cosign signatures, SBOM | INV-15 | Release pipeline verification |

### Repudiation

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| R1 | A user denies deleting or overwriting files | Audit entry for every mutation, auth event and share creation, with `sub`, IP and request ID | INV-13 | Route audit test asserts each mutating route logs |
| R2 | Audit log tampering by the app user | Append-only open; recommend shipping logs to journald or a remote sink | INV-13 | Docs + config test |

### Information disclosure

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| I1 | Reading outside a user's roots or perms | Deny-by-default rules; root chosen by name from rules, never from a client path | INV-03 | Route permission audit + authZ tests |
| I2 | Stored XSS via uploaded HTML/SVG stealing sessions | Content origin + `Content-Disposition: attachment` + `nosniff` + `CSP: sandbox` | INV-05 | Header tests on every content route |
| I3 | XSS in app pages via filenames | `html/template` only, strict CSP, no inline script | INV-06 | Lint ban on `text/template` for HTML; CSP header test |
| I4 | Secrets in logs, errors or URLs | No tokens/cookies in logs; generic client errors; share token in the path, never logged in full | INV-14 | Log-scrubbing test |
| I5 | Directory listing reveals more than allowed | Listing goes through the same authZ and `fsroot` as reads | INV-01, INV-03 | AuthZ tests |
| I6 | OIDC tokens leaked to the browser | Tokens discarded after the callback; server-side session only | INV-08 | Response inspection test |

### Denial of service

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| D1 | Disk exhaustion via uploads | Per-request and per-root size limits; optional free-space floor | INV-12 | Limit tests |
| D2 | Slowloris / connection exhaustion | Server timeouts (read-header, read, write, idle); `MaxHeaderBytes` | — | Config test |
| D3 | Zip-download bombs (huge folders) | Streaming with an entry/byte cap; cancel on client disconnect | — | Test |
| D4 | Login flood | Rate limit `/login` and the callback per IP | INV-11 | Test |

### Elevation of privilege

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| E1 | Remote code execution via a command feature | No such feature; `os/exec` banned | INV-02 | `depguard`/`forbidigo` in CI |
| E2 | A bug in Shelf leads to host compromise | Unprivileged user, systemd sandboxing, Landlock limited to roots + config + state dir | — | `systemd-analyze security` score; Landlock self-test at startup |
| E3 | Group-claim manipulation at the IdP (A5) | Our config owns the group→perm map; unknown groups get nothing | INV-03 | AuthZ tests |
| E4 | Share link widened to write or other paths | Links are read-only and bound to one path, which the HMAC covers | INV-16 | Unit tests |

## Risk decisions

| Risk | Decision | Revisit |
|---|---|---|
| Hard links planted inside a root by a local shell user (A7) can expose a file's content even if the original is outside the root. `os.Root` can't detect this. | Accept for v1; document that roots must not be writable by untrusted local users. | Before v1 release |
| Bind mounts or other mount points inside a root are followed. | Accept; document. Landlock rules still bound access. | Before v1 release |
| A compromised IdP (A5) can sign in as anyone in an allowed group. | Accept (inherent to delegated authentication); recommend keeping the IdP private and updated, plus an optional `sub` allowlist per rule. | Architecture phase |
| Landlock unavailable (kernel < 5.13, or non-Linux). | Run in best-effort mode with a loud startup warning; `os.Root` is still the main control. | Architecture phase |

## Remediation plan

Every row above becomes acceptance criteria on the stories that implement it. Owners are assigned at sprint planning.

| Area | Epic |
|---|---|
| T1, T2, I5, E1, E2 | E1 Foundation & confinement |
| S1–S5, T3, I6, D4, E3 | E2 Auth |
| I1, I2, I3, D3 | E3 Browse & download |
| T4, D1, R1 | E4 Upload & mutate |
| S6, E4, R2 | E5 Sharing & audit |
| T5 | E6 Release |

## Open questions

- Separate content origin as a **requirement**, or `CSP: sandbox` + attachment as an acceptable fallback for single-domain installs? (Architect, with the user.)
- Session store: in-memory (logout on restart) or a small file-backed store? (Architect.)
- Does Pocket ID support RP-initiated or back-channel logout in a form we can rely on? (Verify against its current docs during the architecture phase.)
- Minimum supported kernel or distro for Landlock enforcement? (User.)
- Should downloads be audited by default (privacy vs. accountability)? (User.)
