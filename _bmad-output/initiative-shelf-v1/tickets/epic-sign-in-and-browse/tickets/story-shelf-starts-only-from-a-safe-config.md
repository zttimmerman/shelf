---
id: 5
type: story
title: "Shelf starts only from a safe config"
parent: epic-sign-in-and-browse
covers: [E01-REQ-06, E01-REQ-07, E01-REQ-08, E01-REQ-09, E01-REQ-10, E01-REQ-11, E01-REQ-12, E01-REQ-42, E01-REQ-44, E01-REQ-45, E01-REQ-46, E01-REQ-47, E01-REQ-48]
okrs: [OKR-5]
invariants: [INV-01, INV-02, INV-03, INV-06, INV-07, INV-11, INV-14, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [1]
refined: false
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
- **Lint gates:** WHEN code outside `fsroot`, `config` or `state` calls a banned filesystem API, the `forbidigo` CI gate shall fail (INV-01).
- **No exec:** WHEN any package imports `os/exec` or `plugin`, the `depguard` CI gate shall fail (INV-02).
- **Templates:** WHEN code imports `text/template` for HTML or calls `template.HTML(`, the `forbidigo` CI gate shall fail (INV-06).
- **Dependencies:** WHEN a direct dependency outside the allowlist is added, the `depguard` CI gate shall fail (INV-15).
- **Scans:** WHEN `govulncheck` or `gosec` reports an unsuppressed finding, CI shall fail.
- **E01-REQ-42 — Config not writable by others:** IF `/config/shelf.toml` is group- or world-writable, THEN Shelf shall refuse to start and log the `chmod` that fixes it.
- **No secrets in logs:** The log-scrubbing test shall fail when a cookie value, a token or file contents appear in any log line (INV-14).
- **E01-REQ-44 — Pinned parser:** `go.mod` and `go.sum` shall pin `github.com/pelletier/go-toml/v2` at v2.4.3 with the hashes the TOML parser ADR gives.
- **E01-REQ-44 — Allowlist entry:** The `depguard` allowlist shall name `github.com/pelletier/go-toml/v2` as its only third-party module.
- **E01-REQ-44 — One importer:** WHEN a package other than `internal/config` imports go-toml, the lint gate shall fail.
- **E01-REQ-44 — Strict decode:** `internal/config` shall decode the config through one function that calls `DisallowUnknownFields()` before `Decode`.
- **E01-REQ-44 — No lax decode:** WHEN any code calls `toml.Unmarshal`, the `forbidigo` CI gate shall fail.
- **E01-REQ-44 — Key and position:** IF decoding finds unknown keys, THEN Shelf shall log each key with its line and column before refusing to start.
- **E01-REQ-44 — No file excerpt:** Shelf shall never log the parser error's quoted lines from the config file (INV-14).
- **E01-REQ-45 (T5) — htmx pin:** WHEN the embedded `web/static/htmx.min.js` differs from the htmx ADR's SHA-256, `go test ./...` shall fail.
- **E01-REQ-45 — Static origin only:** IF a rendered page loads a script or stylesheet whose URL does not start with `/static/`, THEN the template test shall fail.
- **E01-REQ-45 — htmx settings:** Shelf shall put the htmx ADR's fixed `htmx-config` meta tag in the `<head>` of every app page.
- **E01-REQ-45 — Settings checked:** IF a rendered page lacks the htmx ADR's exact `htmx-config` meta tag, THEN the template test shall fail.
- **E01-REQ-45 — Static handler:** Shelf shall serve the embedded `/static` files through its own handler, never `http.FileServer` (INV-01).
- **E01-REQ-45 — No sniffing:** Shelf shall send each `/static` file with its content type and `X-Content-Type-Options: nosniff`.
- **E01-REQ-45 — Indicator styles:** Shelf's static stylesheet shall hold the two htmx indicator rules the htmx ADR gives.
- **E01-REQ-46 — App port default:** WHEN the config has no `app_port`, Shelf shall use 443 as the app origin's public port.
- **E01-REQ-46 — Bad app port:** IF `app_port` is not a TOML integer from 1 to 65535, THEN Shelf shall refuse to start and name the key.
- **E01-REQ-46 — Distinct public ports:** IF `app_port` equals `files_port`, THEN Shelf shall refuse to start.
- **E01-REQ-46 — Listener key:** The config schema shall name the app listener's port with a key distinct from `app_port`.
- **E01-REQ-46 — App origin:** Shelf shall build the app origin from `host` and `app_port`, leaving the port out when it is 443.
- **E01-REQ-46 — Files origin:** Shelf shall build the CSP files origin from `host` and `files_port` only, whatever `app_port` holds (INV-06).
- **E01-REQ-47 — Release build:** The release build command shall set `CGO_ENABLED=0`, `GOWORK=off`, `-trimpath` and `-ldflags="-s -w"`, with no build tags.
- **E01-REQ-47 — Route audit environment:** CI shall run the route-audit test with `CGO_ENABLED=0` and the release `GOOS` and `GOARCH`.
- **E01-REQ-48 — Own config warned:** IF `/config/shelf.toml` is owned by Shelf's effective uid, THEN Shelf shall log one startup warning naming the fix.
- **E01-REQ-48 — Warning only:** WHILE `/config/shelf.toml` is owned by Shelf's effective uid and passes every other check, Shelf shall start.

## Invariants & Boundaries

- Binding invariants: `INV-01` (lint ban), `INV-02` (no exec), `INV-03` (route audit), `INV-06` (template ban), `INV-07` (CSRF, port-aware `Origin`), `INV-11` (fail closed), `INV-14` (log scrubbing), `INV-15` (allowlist, scans)
- Threat rows and their negative tests here: S5 (start refused without auth mode), T3 (CSRF and `Origin` negatives on a test-only route, `app_port` origins), T5 (dependency pin, allowlist and vendored htmx checksum only; signed releases stay in E05), D2 (timeouts set), E1 (exec ban), I3 (`/static`-only scripts, htmx settings), I4 (log scrubbing, no config excerpt).
- Contracts written here: the config schema (accounts, groups, rules, folders, `host`, `app_port`, `files_port`, the listener port keys, `trusted_proxies`, `read_only`), the route registry with permission names, and the release build command, as docs under `docs/`.
- Must not add: any audit, Landlock or stand-in config key (audit rotation, Landlock and stand-in ADRs).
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
| E01-REQ-45 (T5) | Vendored htmx as shipped; then one byte changed | `TestVendoredHTMXMatchesPin` passes; then fails naming both hashes | CI fixture |
| E01-REQ-42 | Config at mode 0664; 0666; 0644; 0600 | Refuses; refuses; starts; starts | Startup test |
| INV-14 | Request carrying a session cookie and identity headers | No cookie value in any log line | Log-scrubbing test |
| E01-REQ-44 | Misspelt top-level key `read_onyl`; misspelt nested key `paht` in `[[folder]]` | Refuses each; log names the key with line and column; no quoted config lines in the log | Startup test |
| E01-REQ-44 (T5) | `go.mod`, `go.sum` and `.golangci.yml` | go-toml v2.4.3 with the ADR's two hashes; the only third-party allowlist entry | CI check |
| E01-REQ-44 | Fixture importing go-toml outside `internal/config`; fixture calling `toml.Unmarshal` | Lint fails on each | CI lint fixture |
| E01-REQ-45 (I3) | Page fixture with a script from another origin; a stylesheet not under `/static/`; a missing or altered `htmx-config` tag | Template test fails on each | Template test |
| E01-REQ-45 | GET `/static/htmx.min.js` and the stylesheet | 200; JavaScript and CSS content types; `nosniff`; stylesheet holds both indicator rules | Integration test |
| E01-REQ-46 | `TestConfigAppPort`: key absent; `443`, `9443`, `65535`; `0`, `65536`, `-1`, `"9443"`; `app_port` equal to `files_port` | 443; accepted; each refused naming the key; refused | Table test |
| E01-REQ-46 | `TestAppOriginUsesAppPort`: `app_port` absent or 443; 9443 | `https://<host>`; `https://<host>:9443` | Unit test |
| E01-REQ-46 (T3) | `TestOriginCheckUsesAppPort`: `app_port = 9443`, POST `Origin` `https://<host>:9443`; `https://<host>`; `https://<host>:443`; `https://<host>:<files_port>`. Default port: `https://<host>`; `https://<host>:9443` | Passes; 403; 403; 403. Passes; 403 | Negative tests |
| E01-REQ-46 | CSP header with `app_port` absent and with 9443 | Files origin is `https://<host>:<files_port>` both times | CSP header test |
| E01-REQ-47 | `go version -m` on the CI release build; the route-audit CI job's environment | `CGO_ENABLED=0`, `-trimpath`, `-s -w`, no `-tags`; route audit runs with `CGO_ENABLED=0` | CI check |
| E01-REQ-48 | `shelf.toml` at 0644 owned by Shelf's uid; at 0644 owned by another uid | One WARN, then starts; no WARN, starts | Startup test with an injected file owner |

Verify: run Shelf with each bad config from the test set, including a misspelt key and a bad `app_port`, and watch it refuse; run it with the sample config and see both listeners up within 2 s, `/healthz` 200, the files port 404 and `/static/htmx.min.js` served with `nosniff`.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3), sections Consistency conventions, Design paradigm and boundaries, Structural seed and operations
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md (`host`, `files_port` and `app_port` config values)
- decision — _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md, sections Decision and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md, sections Decision and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, sections Trust path, Confirmation and Follow-up for other tickets
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md, sections Rule set (build) and Consequences (`shelf.toml` ownership)
- security — docs/security-invariants.md, INV-01, INV-02, INV-03, INV-06, INV-07, INV-11, INV-14, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE)

## Notes

- High risk: one check beyond the criteria — run `bmad-review` with the security lens on the config schema doc before story 6 starts, since every epic depends on it.
- Assumption: the default files port is 8443 and the app listener's default port is chosen by the builder; both are config values.
- Assumption: the app listener's port key is `app_listen_port`, the stand-in ADR's example name; any name distinct from `app_port` meets E01-REQ-46.
- Assumption: the release build command (E01-REQ-47) lands here, not in story 7 as the stand-in ADR's follow-up lists `-s -w`. Story 6's check X-2 needs the stripped release build before story 7, and the Landlock ADR names this story as an owner of the build.
- Refined 2026-12-23: carries the follow-ups for this story from the TOML parser, htmx pin, stand-in and Landlock ADRs (E01-REQ-44 … E01-REQ-48). The Landlock rule set and self-test stay in story 8.
- Size: this story is near the limit of one review (see the refinement report).
