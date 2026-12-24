---
id: 5
type: story
title: "Shelf starts only from a safe config"
parent: epic-sign-in-and-browse
covers: [E01-REQ-06, E01-REQ-07, E01-REQ-08, E01-REQ-09, E01-REQ-10, E01-REQ-11, E01-REQ-12, E01-REQ-42, E01-REQ-44, E01-REQ-46, E01-REQ-48]
okrs: [OKR-5]
invariants: [INV-03, INV-06, INV-07, INV-10, INV-11, INV-14]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [10]
refined: true
hitl: false
risk: high
---

# Shelf starts only from a safe config

## Description

`cmd/shelf` reads `/config/shelf.toml`, refuses to start on anything unsafe, and opens the app and files listeners on localhost, under the CI gates and release build from story 10. It writes the config schema and route registry contracts as docs.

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
- **E01-REQ-06 — Same listener ports:** IF the app listener's port equals the files listener's port, THEN Shelf shall refuse to start.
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
- **E01-REQ-42 — Config not writable by others:** IF `/config/shelf.toml` is group- or world-writable, THEN Shelf shall refuse to start and log the `chmod` that fixes it.
- **No secrets in logs:** The log-scrubbing test shall fail when a cookie value, a token or file contents appear in any log line (INV-14).
- **E01-REQ-44 — Strict decode:** `internal/config` shall decode the config through one function that calls `DisallowUnknownFields()` before `Decode`.
- **E01-REQ-44 — Key and position:** IF decoding finds unknown keys, THEN Shelf shall log each key with its line and column before refusing to start.
- **E01-REQ-44 — No file excerpt:** Shelf shall never log the parser error's quoted lines from the config file (INV-14).
- **E01-REQ-46 — App port default:** WHEN the config has no `app_port`, Shelf shall use 443 as the app origin's public port.
- **E01-REQ-46 — Bad app port:** IF `app_port` is not a TOML integer from 1 to 65535, THEN Shelf shall refuse to start and name the key.
- **E01-REQ-46 — Distinct public ports:** IF `app_port` equals `files_port`, THEN Shelf shall refuse to start.
- **E01-REQ-46 — Listener key:** The config schema shall name the app listener's port with a key distinct from `app_port`.
- **E01-REQ-46 — App origin:** Shelf shall build the app origin from `host` and `app_port`, leaving the port out when it is 443.
- **E01-REQ-46 — Files origin:** Shelf shall build the CSP files origin from `host` and `files_port` only, whatever `app_port` holds (INV-06).
- **E01-REQ-48 — Own config warned:** IF `/config/shelf.toml` is owned by Shelf's effective uid, THEN Shelf shall log one startup warning naming the fix.
- **E01-REQ-48 — Warning only:** WHILE `/config/shelf.toml` is owned by Shelf's effective uid and passes every other check, Shelf shall start.

## Invariants & Boundaries

- Binding invariants: `INV-03` (route audit), `INV-06` (CSP files origin), `INV-07` (CSRF, port-aware `Origin`), `INV-10` (loopback-only `trusted_proxies`), `INV-11` (fail closed), `INV-14` (log scrubbing, no config excerpt)
- Threat rows and their negative tests here: S1 (loopback-only `trusted_proxies`), S5 (start refused without auth mode), T3 (CSRF and `Origin` negatives on a test-only route, `app_port` origins), D2 (timeouts set), I4 (log scrubbing, no config excerpt).
- Contracts written here: the config schema (accounts, groups, rules, folders, `host`, `app_port`, `files_port`, the listener port keys, `trusted_proxies`, `read_only`), and the route registry with permission names, as docs under `docs/`.
- Must not add: any audit, Landlock or stand-in config key (audit rotation, Landlock and stand-in ADRs).
- Must not change: the CI gates, pins and release build from story 10. No sign-in, sessions or folder listing (stories 6 and 8). No real change routes (E04).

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
| E01-REQ-42 | Config at mode 0664; 0666; 0644; 0600 | Refuses; refuses; starts; starts | Startup test |
| INV-14 | Request carrying a session cookie and identity headers | No cookie value in any log line | Log-scrubbing test |
| E01-REQ-44 | Misspelt top-level key `read_onyl`; misspelt nested key `paht` in `[[folder]]` | Refuses each; log names the key with line and column; no quoted config lines in the log | Startup test |
| E01-REQ-46 | `TestConfigAppPort`: key absent; `443`, `9443`, `65535`; `0`, `65536`, `-1`, `"9443"`; `app_port` equal to `files_port` | 443; accepted; each refused naming the key; refused | Table test |
| E01-REQ-46 | `TestAppOriginUsesAppPort`: `app_port` absent or 443; 9443 | `https://<host>`; `https://<host>:9443` | Unit test |
| E01-REQ-46 (T3) | `TestOriginCheckUsesAppPort`: `app_port = 9443`, POST `Origin` `https://<host>:9443`; `https://<host>`; `https://<host>:443`; `https://<host>:<files_port>`. Default port: `https://<host>`; `https://<host>:9443` | Passes; 403; 403; 403. Passes; 403 | Negative tests |
| E01-REQ-46 | CSP header with `app_port` absent and with 9443 | Files origin is `https://<host>:<files_port>` both times | CSP header test |
| E01-REQ-48 | `shelf.toml` at 0644 owned by Shelf's uid; at 0644 owned by another uid | One WARN, then starts; no WARN, starts | Startup test with an injected file owner |

Verify: run Shelf with each bad config from the test set, including a misspelt key and a bad `app_port`, and watch it refuse; run it with the sample config and see both listeners up within 2 s, `/healthz` 200 and the files port 404.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3), sections Consistency conventions, Design paradigm and boundaries, Structural seed and operations
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md (`host`, `files_port` and `app_port` config values)
- decision — _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md, sections Decision and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, sections Trust path, Confirmation and Follow-up for other tickets
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md, sections Rule set (build) and Consequences (`shelf.toml` ownership)
- security — docs/security-invariants.md, INV-03, INV-06, INV-07, INV-10, INV-11, INV-14
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)

## Notes

- High risk: one check beyond the criteria — run `bmad-review` with the security lens on the config schema doc before story 6 starts, since every epic depends on it.
- Assumption: the default files port is 8443 and the app listener's default port is chosen by the builder; both are config values.
- Decision: 2026-12-23 — the author named the app listener's port key `app_listen_port`, the stand-in ADR's example name (E01-REQ-46).
- Refined 2026-12-23: carries the follow-ups for this story from the TOML parser, stand-in and Landlock ADRs (E01-REQ-44's strict decode, E01-REQ-46, E01-REQ-48). The pins, htmx and release build are story 10's; the Landlock rule set and self-test stay in story 8.
- Decision: 2026-12-23 — the author split the old story 5: CI gates and supply chain went to story 10, built first; this story keeps config, listeners, CSRF and the route audit.
- From story 10: the web page check (web/web_test.go) renders each page with nil data; when adding pages, render each with representative data too, so markup inside {{if}}/{{range}} is checked. A package that needs syscall (the config owner check uses syscall.Stat_t) is already excluded only for internal/config.
- From the CI gates security review (review-ci-gates-security-2026-12-24.md, rows 17-23): when adding the first pages, make web/web_test.go's page check quote-aware (a > inside a quoted attribute, attributes with no space before them, unreadable rel), ban <base>, javascript: URLs, <iframe>/<object>/<embed>/<meta http-equiv>, check htmx-config is first in <head> on every page, and have the route audit check that every text/html response goes through web.RenderPage (INV-06).
