---
id: 5
type: story
title: "Shelf starts only from a safe config"
parent: epic-sign-in-and-browse
covers: [E01-REQ-06, E01-REQ-07, E01-REQ-08, E01-REQ-09, E01-REQ-10, E01-REQ-11, E01-REQ-12, E01-REQ-42]
okrs: [OKR-5]
invariants: [INV-01, INV-02, INV-03, INV-06, INV-07, INV-11, INV-14, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [1]
refined: true
hitl: false
risk: high
---

# Shelf starts only from a safe config

## Description

The first Go code: `cmd/shelf` reads `/config/shelf.toml`, refuses to start on anything unsafe, and opens the app and files listeners on localhost, with the CI security gates that every later story runs under. It writes the config schema and route registry contracts as docs.

## Requirements

- **E01-REQ-06 — Unknown key:** IF the config holds an unknown key, THEN Shelf shall refuse to start and log the key's name.
- **E01-REQ-06 — No host:** IF the config has no `host`, THEN Shelf shall refuse to start.
- **E01-REQ-06 — No files port:** IF the config has no usable files port, THEN Shelf shall refuse to start.
- **E01-REQ-06 — Undefined group:** IF a rule names a group the config does not define, THEN Shelf shall refuse to start.
- **E01-REQ-06 — Undefined folder:** IF a rule names a folder the config does not define, THEN Shelf shall refuse to start.
- **E01-REQ-06 — Bad access value:** IF a rule's `access` is neither `view` nor `modify`, THEN Shelf shall refuse to start.
- **E01-REQ-06 — No auth mode:** IF the config names no auth mode, THEN Shelf shall refuse to start (INV-11).
- **E01-REQ-06 — No trusted proxy:** IF the auth mode is Tailscale and `trusted_proxies` is empty, THEN Shelf shall refuse to start.
- **E01-REQ-06 — Non-loopback proxy:** IF a `trusted_proxies` entry is not a loopback address, THEN Shelf shall refuse to start (S1).
- **E01-REQ-06 — Same ports:** IF the app port equals the files port, THEN Shelf shall refuse to start.
- **E01-REQ-06 — Missing folder root:** IF a named folder's directory cannot be opened, THEN Shelf shall refuse to start.
- **E01-REQ-07 — Localhost only:** WHEN Shelf starts with a valid config, Shelf shall bind the app and files listeners to loopback addresses only.
- **E01-REQ-07 — Health check:** WHEN `/healthz` is requested on the app listener, Shelf shall answer 200 with no account data.
- **E01-REQ-08 — Files port 404:** WHEN any request reaches the files listener, Shelf shall answer 404 while no viewing-link route exists.
- **E01-REQ-08 — Listener decides routes:** Shelf shall pick routes by listener, never by the `Host` header (AD-2).
- **E01-REQ-08 — Files port ignores identity:** The files listener shall ignore every cookie and identity header on its requests.
- **E01-REQ-09 — Read-only mode:** WHILE `read_only = true`, Shelf shall register no route marked as a change route.
- **E01-REQ-10 — Timeouts:** Shelf shall set read-header, read, write and idle timeouts and `MaxHeaderBytes` on both listeners.
- **E01-REQ-11 — Startup time:** WHEN Shelf starts with a valid config, Shelf shall have both listeners ready within 2 s.
- **E01-REQ-12 (OKR-5) — Request log:** WHEN Shelf finishes a request, Shelf shall log one `log/slog` JSON line with request ID, route, status and duration.
- **Route registry:** WHEN a route is registered without a permission or public-allowlist entry, the route-audit test shall fail (INV-03).
- **Files-port registry:** WHEN a files-port route is registered without a viewing-link requirement, the route-audit test shall fail (INV-03).
- **CSRF middleware:** IF a POST lacks a valid CSRF token, THEN the CSRF middleware shall refuse it with 403 (INV-07).
- **Origin check:** IF a POST's `Origin` differs from the app origin in scheme, host or port, THEN the CSRF middleware shall refuse it with 403.
- **Change routes guarded:** WHEN a change route is registered outside the CSRF middleware, the route-audit test shall fail.
- **No GET changes:** WHEN a change route is registered on GET or HEAD, the route-audit test shall fail (T3).
- **Log times:** Shelf shall write log times in RFC 3339 UTC.
- **Lint gates:** WHEN code outside `fsroot`, `config` or `state` calls a banned filesystem API, the `forbidigo` CI gate shall fail (INV-01).
- **No exec:** WHEN any package imports `os/exec` or `plugin`, the `depguard` CI gate shall fail (INV-02).
- **Templates:** WHEN code imports `text/template` for HTML or calls `template.HTML(`, the `forbidigo` CI gate shall fail (INV-06).
- **Dependencies:** WHEN a direct dependency outside the allowlist is added, the `depguard` CI gate shall fail (INV-15).
- **Scans:** WHEN `govulncheck` or `gosec` reports an unsuppressed finding, CI shall fail.
- **htmx pin:** WHEN the vendored htmx file's checksum differs from the htmx ADR, the build check shall fail.
- **E01-REQ-42 — Config not writable by others:** IF `/config/shelf.toml` is group- or world-writable, THEN Shelf shall refuse to start and log the `chmod` that fixes it.
- **No secrets in logs:** The log-scrubbing test shall fail when a cookie value, a token or file contents appear in any log line (INV-14).

## Invariants & Boundaries

- Binding invariants: `INV-01` (lint ban), `INV-02` (no exec), `INV-03` (route audit), `INV-06` (template ban), `INV-07` (CSRF, port-aware `Origin`), `INV-11` (fail closed), `INV-14` (log scrubbing), `INV-15` (allowlist, scans)
- Threat rows and their negative tests here: S5 (start refused without auth mode), T3 (CSRF and `Origin` negatives on a test-only route), D2 (timeouts set), E1 (exec ban), I4 (log scrubbing).
- Contracts written here: the config schema (accounts, groups, rules, folders, `host`, ports, `trusted_proxies`, `read_only`) and the route registry with permission names, as docs under `docs/`.
- Must not change: no sign-in, sessions or folder listing (stories 6 and 8). No real change routes (E04).

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-06 | Each bad config: unknown key, no `host`, no files port, undefined group, undefined folder, bad `access`, no auth mode, empty `trusted_proxies`, missing folder directory | Non-zero exit; one log line naming the problem; no listener opened | Table test on startup |
| E01-REQ-06 | AD-3 sample config (admins, family, media) | Starts | Startup test |
| E01-REQ-07 | Valid config | Both listeners on 127.0.0.1 or ::1 only; `/healthz` 200 | Integration test |
| E01-REQ-08 | GET, HEAD, POST to any path on the files port, with and without a session cookie and identity headers | 404 every time; same body | Integration test |
| E01-REQ-09 | `read_only = true` with a test-only change route | Route not registered | Unit test on the registry |
| E01-REQ-10 | Started servers | Each timeout and `MaxHeaderBytes` is non-zero | Config test |
| E01-REQ-10 | Client sends headers one byte per second | Connection closed at the read-header timeout | Integration test |
| E01-REQ-11 | Valid config, cold start | Listeners ready within 2 s | Timed test |
| E01-REQ-12 | Any request | One JSON log line with request ID, route, status, duration | Log capture test |
| INV-03 | Router with a route lacking a permission | Route-audit test fails | Fixture test |
| INV-07 | Test POST with no token; bad token; `Origin` on the files port; other host | 403 each | Negative tests |
| INV-03 | Files-port route without a viewing-link requirement; change route outside CSRF; change route on GET | Route-audit test fails on each | Fixture test |
| E01-REQ-06 (S1) | `trusted_proxies = ["10.0.0.5"]`; app port equal to files port | Refuses to start | Startup test |
| E01-REQ-08 | App-only path sent to the files port with the app `Host` header | 404 | Integration test |
| INV-01, INV-02, INV-06, INV-15 | Fixture files calling `os.Open`; importing `os/exec` or `plugin`; calling `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec`; importing `text/template` for HTML; calling `template.HTML(`; importing a module outside the allowlist | Lint fails on each | CI lint fixture |
| Scans | `govulncheck` and `gosec` in CI | Pass, with a written reason for each suppression | CI gate |
| htmx pin | Vendored htmx changed by one byte | Build check fails | CI fixture |
| E01-REQ-42 | Config at mode 0664; 0666; 0644; 0600 | Refuses; refuses; starts; starts | Startup test |
| INV-14 | Request carrying a session cookie and identity headers | No cookie value in any log line | Log-scrubbing test |

Verify: run Shelf with each bad config from the test set and watch it refuse; run it with the sample config and see both listeners up within 2 s, `/healthz` 200 and the files port 404.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3), sections Consistency conventions, Design paradigm and boundaries, Structural seed and operations
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md (`host` and `files_port` config values)
- security — docs/security-invariants.md, INV-01, INV-02, INV-03, INV-06, INV-07, INV-11, INV-14, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)

## Notes

- High risk: one check beyond the criteria — run `bmad-review` with the security lens on the config schema doc before story 6 starts, since every epic depends on it.
- Assumption: the default files port is 8443 and the default app port is chosen by the builder; both are config values.
- From 1.2 (author, 2026-12-23): add optional config key app_port (default 443) beside files_port; the app origin and the INV-07 Origin check use host + app_port.
- From 1.2 (2026-12-23): carry the work in decision-record-dev-identity-stand-in.md, section Follow-up for other tickets (app_port tests; give the listener key a distinct name, e.g. app_listen_port).
