# Security Invariants

These rules are not negotiable for Shelf. Every story, code change and review is checked against them. Each one has an automated check. Where a check doesn't exist yet, building it is part of the epic that introduces the rule.

**Changing an invariant requires an ADR** (`_bmad-output/initiative-shelf-v1/`), reviewed by the user. A dev agent must never weaken, work around or "temporarily" disable one. If a story seems to need that, stop and raise it.

Threat IDs (T1, I2, …) refer to `_bmad-output/initiative-shelf-v1/threat-model.md`.

---

### INV-01 — All filesystem access goes through `internal/fsroot`
Served files are only touched through `internal/fsroot`, which wraps Go's `os.Root`, one per configured root. No other package calls `os.Open`, `os.OpenFile`, `os.Create`, `os.ReadFile`, `os.WriteFile`, `os.Remove*`, `os.Rename`, `os.Mkdir*`, `os.Stat`, `os.Lstat`, `os.ReadDir`, `os.Chmod`, `os.Symlink`, `os.Link`, `os.DirFS`, `filepath.Walk*`, `http.Dir` or `http.FileServer`.
- *Exceptions:* `internal/config` may read the config file; `internal/state` may manage Shelf's own state directory. Neither ever receives a request-derived path.
- *Enforced by:* `forbidigo` in `golangci-lint`, with exclusions by path; the attack corpus and fuzz tests on `fsroot`. *Threats:* T1, T2, I5.

### INV-02 — No process execution
No `os/exec`, `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec` or `plugin` anywhere.
- *Enforced by:* `depguard` (deny `os/exec`, `plugin`) + `forbidigo`. *Threat:* E1.

### INV-03 — Authorization is deny-by-default
Every route declares its required permission when registered. The only public routes are `/login`, `/oidc/callback`, `/healthz`, `/static/*` and `/s/{token}`. A user's access is the union of the rules matching their groups; no match means no access. The root is chosen by **name** from the rules, never from a client-supplied filesystem path. The files port has no session routes. Each of its routes requires a valid viewing link, and its route registry is audited the same way. (Amended 2026-12-22 by the [viewing links ADR](../_bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md).)
- *Enforced by:* a route-audit test that enumerates the router and fails on any route without a permission or public-allowlist entry; authZ table tests. *Threats:* I1, I5, E3.

### INV-04 — Request paths are validated before reaching `fsroot`
Paths from clients are slash-separated and relative to a named root. Reject paths that are invalid UTF-8, contain NUL or backslash, are absolute, or have any `..` component. Don't "clean" a bad path into a good one; reject it. This is defense in depth; `os.Root` remains the actual boundary.
- *Enforced by:* the attack corpus (encoded, double-encoded, Unicode-confusable and overlong forms) and fuzz tests. *Threat:* T1.

### INV-05 — User content never runs on the app origin
File bytes are served only from content routes, which set `Content-Disposition: attachment` (or inline only on the separate content origin), `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: sandbox; default-src 'none'`. Never render user HTML/SVG/XML inline on the app origin.
- *Enforced by:* header tests on every content route. *Threat:* I2.

### INV-06 — App pages: strict CSP, safe templating
App pages send `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' <files origin>; media-src 'self' <files origin>; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`. `<files origin>` is the exact scheme, host and port of the files listener, built from config at startup; no wildcard. E02's text story adds `frame-src <files origin>`, for text shown in an `<iframe sandbox="">`. (Amended 2026-12-22 by the [files-port CSP ADR](../_bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md), and 2026-12-29 by the [text frame ADR](../_bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md).) No inline scripts or styles, and no `template.HTML`/`template.JS` built from user data. HTML is produced only with `html/template`.
- *Enforced by:* `forbidigo` ban on `text/template` outside non-HTML uses and on `template.HTML(` conversions; CSP header test. *Threat:* I3.

### INV-07 — State changes need POST + CSRF
GET and HEAD have no side effects. Every state-changing request requires a valid synchronizer CSRF token **and** an `Origin` matching the configured app origin.
- *Enforced by:* the route-audit test (mutating handlers must sit behind the CSRF middleware); negative tests. *Threat:* T3.

### INV-08 — Server-side sessions only
Session IDs are 256-bit random values from `crypto/rand`, in a cookie with `HttpOnly; Secure; SameSite=Lax; Path=/` and the `__Host-` prefix. The ID is rotated on login. Absolute and idle timeouts are enforced server-side. IdP tokens are never sent to the browser or stored after the callback.
- *Enforced by:* session tests; response inspection test. *Threats:* S4, I6.

### INV-09 — OIDC is validated strictly
Authorization code flow only, with PKCE S256 and single-use `state` and `nonce`. ID tokens are verified for signature (JWKS), `iss`, `aud`, `exp` and `nonce`, with an alg allowlist (asymmetric only; never `none` or `HS*`).
- *Enforced by:* the OIDC negative test matrix. *Threats:* S2, S3.

### INV-10 — Proxy identity headers are trusted only from configured proxies
Forward-auth identity headers and `X-Forwarded-*` are honored only when the TCP peer is in `trusted_proxies`; otherwise they are removed before any handler runs.
- *Enforced by:* integration test. *Threat:* S1.

### INV-11 — No default credentials; fail closed at startup
There are no built-in passwords. Shelf refuses to start without a configured auth mode, refuses insecure combinations (such as OIDC without HTTPS, except on `localhost` in dev mode), and rate-limits login endpoints. The break-glass token is single-use, short-lived, CLI-issued and audited.
- *Enforced by:* startup config tests. *Threats:* S5, D4.

### INV-12 — Writes are bounded and atomic
Uploads are written to a temp file inside the destination directory (through `fsroot`), fsynced, then renamed. Size limits are enforced on bytes actually received, never on a client-declared length. Overwriting requires an explicit flag. Deletes go to trash unless the operator disables it.
- *Enforced by:* upload interruption and limit tests. *Threats:* T4, D1.

### INV-13 — Everything that changes state is audited
Every mutation, login, logout, failed login, share creation and break-glass use writes one JSON line: timestamp, request ID, `sub`, source IP, action, root, path, result. The line goes to the audit log file and to stdout; while the file cannot be written, the stdout line is the record, and the action fails only if neither copy can be written. The log file is always opened append-only. (Amended 2026-12-23 by the [audit rotation ADR](../_bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md).)
- *Enforced by:* the route-audit test (mutating routes must emit an audit event). *Threats:* R1, R2.

### INV-14 — Secrets never leak
Logs, errors and metrics never contain cookies, tokens, share-link signatures, the client secret or file contents. Client-facing errors are generic, with details logged server-side under the request ID. Shelf refuses to start if a config file holding secrets is group- or world-readable.
- *Enforced by:* log-scrubbing test; startup permission check. *Threat:* I4.

### INV-15 — Dependencies are minimal and verified
Direct dependencies come from an allowlist in `depguard` config. Adding one requires an ADR. `govulncheck` and `gosec` must pass. Releases are reproducible and come with cosign signatures and an SBOM.
- *Enforced by:* CI gates. *Threat:* T5.

### INV-16 — Share links are signed, scoped and read-only
A share token is an HMAC-SHA256, using a server key, over (root name, path, permission = read, expiry, key epoch). It is compared in constant time. Expired or wrong-epoch tokens are rejected, and bumping the epoch revokes every link. A share link never grants write, list-above-target, or any path other than the one signed.
- *Enforced by:* unit + fuzz tests. *Threats:* S6, E4.
