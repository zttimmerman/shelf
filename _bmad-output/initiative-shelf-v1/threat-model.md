---
title: "Shelf — Threat Model (design-time)"
template: security-review
version: 1.6.0
status: draft
created: "2026-12-05"
updated: "2026-12-30"
methods: [STRIDE]
---

# Shelf — Threat Model (design-time)

> E01 is built, and its 17 rows have checks that run on every build ([Checked in E01](#checked-in-e01)). Every other row is still **unverified**: it names the planned control, the invariant that enforces it (`docs/security-invariants.md`), and the check that will move it to `pass`. The Architect should revisit this again before v1 ships.
>
> **v1 scope (2026-12-21):** sign-in is through Tailscale. OIDC, share links and the break-glass token come after v1, so rows marked *post-v1* apply when those features are built.

## Table of Contents

- Scope and system
- Assets, actors and trust boundaries
- Architecture and data flows
- Key request flows
- Findings (STRIDE)
- Checked in E01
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
- **TB6** Shelf process ↔ WebAssembly sandbox. Untrusted media is parsed only inside it, except JPEG, PNG and GIF, which Go's standard library decodes for thumbnails under the limits in the [thumbnail decoding ADR](decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md) (amended 2026-12-29)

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

Status: E01's rows are [checked](#checked-in-e01); every other row is **unverified** (design-time). "Check" is what turns a row into `pass`.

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
| R2 | Audit log tampering by the app user | Append-only open; every entry also on stdout (Docker log, outside the app user's reach); off-box copy through appdata backups, optional remote syslog ([audit rotation ADR](decision-record-audit-rotation/decision-record-audit-rotation.md)) | INV-13 | Story 1.12 audit tests + story 1.7 install notes |

### Information disclosure

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| I1 | Reading outside a user's roots or perms | Deny-by-default rules; root chosen by name from rules, never from a client path | INV-03 | Route permission audit + authZ tests |
| I2 | Stored XSS via uploaded HTML/SVG stealing sessions | Content origin + `Content-Disposition: attachment` + `nosniff` + `CSP: sandbox`; media type from a fixed table, and text only as `text/plain` in a sandboxed frame ([text frame ADR](decision-record-text-frame/decision-record-text-frame.md)) | INV-05 | Header tests on every content route; browser test with HTML and SVG files that hold scripts |
| I3 | XSS in app pages via filenames | `html/template` only, strict CSP, no inline script | INV-06 | Lint ban on `text/template` for HTML; CSP header test |
| I4 | Secrets in logs, errors or URLs | No tokens/cookies in logs; generic client errors; share token in the path, never logged in full | INV-14 | Log-scrubbing test |
| I5 | Directory listing reveals more than allowed | Listing goes through the same authZ and `fsroot` as reads | INV-01, INV-03 | AuthZ tests |
| I6 | *Post-v1.* OIDC tokens leaked to the browser | Tokens discarded after the callback; server-side session only | INV-08 | Response inspection test |

### Denial of service

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| D1 | Disk exhaustion via uploads | Per-request and per-root size limits; optional free-space floor | INV-12 | Limit tests |
| D2 | Slowloris / connection exhaustion | Server timeouts (read-header, read, write, idle); `MaxHeaderBytes`; a streamed file renews its write limit only while data flows | — | Config test; stuck-client test |
| D3 | *Post-v1.* Zip-download bombs (huge folders) | Streaming with an entry/byte cap; cancel on client disconnect | — | Test |
| D4 | *Post-v1:* v1 has no login endpoint (author, 2026-12-22). Login flood | Rate limit `/login` and the callback per IP | INV-11 | Test |
| D5 | A crafted or huge media file exhausts CPU or memory during thumbnailing, repackaging or conversion | Limits on dimensions, memory, run time and concurrent jobs; cancel on client disconnect. Thumbnails: the limits in the [thumbnail decoding ADR](decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md) | — | Limit tests with malicious samples |

### Elevation of privilege

| # | Threat | Planned control | Invariant | Check |
|---|---|---|---|---|
| E1 | Remote code execution via a command feature | No such feature; `os/exec` banned | INV-02 | `depguard`/`forbidigo` in CI |
| E2 | A bug in Shelf leads to host compromise | Unprivileged user, systemd sandboxing, Landlock limited to roots + config + state dir | — | `systemd-analyze security` score; Landlock self-test at startup |
| E3 | Group-claim manipulation at the IdP (A5) | Our config owns the group→perm map; unknown groups get nothing | INV-03 | AuthZ tests |
| E4 | *Post-v1.* Share link widened to write or other paths | Links are read-only and bound to one path, which the HMAC covers | INV-16 | Unit tests |
| E5 | A malicious media file exploits ffmpeg | ffmpeg runs only as WebAssembly inside Shelf, with no filesystem or network access and only the current file's bytes; fresh instance per job | INV-02 | Sandbox test: the module cannot open files or sockets; malicious sample corpus |

## Checked in E01

The rows that E01 owns, as of 2026-12-30, with the tests that E02 has added to them so far, and D5 for thumbnails. Test names are Go tests; scripts are in `deploy/ci/`.

| Row | What runs on every build | Limits |
|---|---|---|
| S1 | `TestUntrustedPeer`, `TestNotOnTailscaledForwardAddress`, `TestFilter`; forged logins against the real image (`check-image.sh`). On the files listener, since E02: `TestForgedAddress`, `TestLinkIsTheOnlyProof`, `TestFilesPortWithoutLink` | — |
| S4 | `TestFixation` | — |
| S5 | `TestParseRefuses`; no stand-in in the release or image (`check-release-exclusion.sh`) | — |
| S7 | `TestRefusedIdentities` | — |
| T1 | `TestValidPath`, `TestBadPaths`, `TestLookAlikePaths`; `FuzzList` for 30 seconds | — |
| T2 | `TestLinks`, `TestLinkRace`, `TestRace`, `TestSearchLinks`, `TestSearchRace` | — |
| T3 | `TestChangeNeedsSessionToken`, `TestOriginCheckUsesAppPort`, `TestCSRFToken` | Middleware only: no change route exists yet. A request without a session signs in before it is refused (to fix before E04's first change route) |
| T5 | Dependency pins, vendored-file checksums, `depguard`, `govulncheck`. A daily scan of the image's programs, which is not a gate | Reproducible builds, signatures and an SBOM come with E05 |
| R2 | `TestAppendOnlyFlags`, `TestTwoEqualCopies` | The off-box copy is the operator's (`docs/install.md`) |
| I1 | `TestFolderAccess`, `TestHiddenFolderLooksMissing`, `TestGrants`, `TestPrivateMounts`, `TestNested`. Thumbnails, also in the cache: `TestThumbAccess`, `TestThumbRealFiles`, `TestThumbnailAccess`, `TestThumbKey` | Some mounts cannot be recognised (`docs/install.md`) |
| I3 | `TestMarkupIsEscaped`, `TestSearchQueryIsText`, `TestHeadersOnEveryResponse`, `TestBadPages` | — |
| I4 | `TestLogsHoldNoSecrets`, `TestNoSecretsAfterSignIn`, `TestProblemsNeverQuoteTheFile` | — |
| I5 | `TestHomeListsPermittedFolders`, `TestHiddenFolderLooksMissing` | — |
| D2 | `TestServerLimits`, `TestSlowHeaders`, `TestLargeHeaders`, `TestListLimit`, `TestSearchLimit`. Streams: `TestStuckClient`, `TestSlowClient`, `TestSessionEndsMidResponse` | No cap on sessions per account, on searches at once, on streams at once, or on thumbnail requests that wait their turn, each with an open file (needed before a wider release). If a waiting request declared a body, Shelf does not notice that its client left |
| D5 | Thumbnails: `TestRefused`, `TestLargeScans`, `TestLateAdobe`, `TestEstimate`, `TestInARow`, `TestTimeLimit`, `TestPanic`, `TestThumbQueue`, `TestThumbsCap`; `FuzzHeader` and `FuzzEstimate` for 30 seconds each | Go's decoders run in the Shelf process, not in a sandbox. The limits need no more than about 510 MB. Repackaging and HEIC come with E03 |
| E1 | `depguard` and `forbidigo`, each proved by a fixture | — |
| E2 | `check-landlock.sh`; the user, capability and config-owner checks in `check-image.sh` | Unraid 7 has no Landlock, so there `os.Root` is the only boundary |
| E3 | `TestGrants`, `TestRefusedIdentities` | — |

## Risk decisions

| Risk | Decision | Revisit |
|---|---|---|
| Hard links planted inside a root by a local shell user (A7) can expose a file's content even if the original is outside the root. `os.Root` can't detect this. | Accept for v1; document that roots must not be writable by untrusted local users. | Before v1 release |
| Bind mounts or other mount points inside a root are followed. | Accept; document. Landlock rules still bound access. | Before v1 release |
| In v1, anyone using an unlocked device signed in to a listed Tailscale account has that account's access. | Accept for v1; document device locking and Tailscale key expiry. | Before v1 release |
| *Post-v1.* A compromised IdP (A5) can sign in as anyone in an allowed group. | Accept (inherent to delegated authentication); recommend keeping the IdP private and updated, plus an optional `sub` allowlist per rule. | Architecture phase |
| JPEG, PNG and GIF files are parsed inside the Shelf process for thumbnails. | Accept (author, 2026-12-29): Go's decoders are memory-safe, and run under hard limits ([ADR](decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)). | When a format is added |
| Nothing limits how many files one account streams at once. | Accept for v1 (author, 2026-12-29): only the author's account signs in. | Before a wider release |
| Landlock unavailable (kernel < 5.13, not enabled, or non-Linux). A check on 2026-12-20 found it unavailable inside a container on the target Unraid server (kernel 6.12.54). | Run in best-effort mode with a loud startup warning; `os.Root` is still the main control. On Unraid, mount only the folders Shelf serves. Decided in the [Landlock ADR](decision-record-landlock/decision-record-landlock.md): Shelf refuses to start if Landlock is present but does not hold. | Before v1 release |

## Remediation plan

Every row above becomes acceptance criteria on the stories that implement it. Owners are assigned at sprint planning.

Epic numbers are the [PRD's](prd-shelf-v1/prd-shelf-v1.md#epic-map).

| Epic | Rows |
|---|---|
| E01 Sign in and browse | S1, S4, S5, S7, T1, T2, T3 (middleware), T5 (pins), R2, I1, I3, I4, I5, D2, E1, E2, E3 |
| E02 View media | I2, I3, D5 (thumbnails), D2 (streams), S1 (files listener). Gaps per story: [security review](review-e02-security-2026-12-29.md#remediation-plan) |
| E03 MKV and HEIC | E5, D5 |
| E04 Manage files | T3 (its routes), T4, D1, R1 |
| E05 Replace filebrowser | T5 (reproducible builds, signatures, SBOM) |
| Post-v1 | S2, S3, S6, I6, E4, D3 (zip download), D4 |

## Open questions

- **Decided (2026-12-20):** a separate content origin is needed for in-browser viewing. **Amended (2026-12-22):** it is required; Shelf refuses to start without it, so no download-only fallback serves bytes from the app origin.
- **Decided (2026-12-22):** the content origin is a second port on the same Tailscale device ([AD-2](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files)). Cookies ignore ports and the two ports are same-site, so `SameSite` does not separate them: the content port ignores cookies and identity headers, and the INV-07 `Origin` check compares scheme, host and port.
- **Decided (2026-12-22):** viewing links are HMAC-signed, scoped to one file and its derived outputs, read-only, and valid only while the session that made them is active ([viewing links ADR](decision-record-viewing-links/decision-record-viewing-links.md)). INV-03 now covers the files port.
- **Decided (2026-12-22):** groups are defined in Shelf's config and every rule names a group, even a group of one, so INV-03 holds as written ([AD-3](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-3--groups-are-defined-in-shelfs-config)).
- **Decided (2026-12-22):** sessions live in memory in v1, and a restart ends them ([AD-5](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-5--sessions-live-in-memory-in-v1)).
- **Answered (2026-12-05), post-v1:** Pocket ID supports RP-initiated logout and, since v2.17.0, back-channel logout.
- **Decided (2026-12-23):** Landlock is best-effort in v1, so there is no minimum kernel ([Landlock ADR](decision-record-landlock/decision-record-landlock.md)). Unraid 7 does not provide it.
- **Decided (2026-12-21):** downloads are audited in v1. The log therefore also records the author's own activity.
