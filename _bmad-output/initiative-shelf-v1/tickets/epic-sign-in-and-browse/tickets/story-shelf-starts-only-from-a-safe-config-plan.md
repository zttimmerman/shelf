---
title: 'Shelf starts only from a safe config'
type: feature
ticket: '5'
created: '2026-12-24'
status: built
baseline_revision: '94428bd2637a58fcab36e67ab3a39a39b0c41bc5'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-06, E01-REQ-07, E01-REQ-08, E01-REQ-09, E01-REQ-10, E01-REQ-11, E01-REQ-12, E01-REQ-42, E01-REQ-44, E01-REQ-46, E01-REQ-48; INV-03, INV-06, INV-07, INV-10, INV-11, INV-14; OKR-5; threats S1, S5, T3, D2, I4

**Problem:** `cmd/shelf` is a placeholder. Nothing reads a config, opens a listener, or gives later stories a route registry that denies by default.

**Approach:** Load and validate `/config/shelf.toml`, refuse to start on anything unsafe, then open the app and files listeners on `127.0.0.1` behind a route registry, CSRF middleware, the INV-06 CSP and a JSON request log. Write the config schema and route registry contracts under `docs/`.

## Boundaries & Constraints

**Always:** INV-03 (no route without a declared permission; public only by allowlist), INV-06 (exact CSP, files origin from `host` and `files_port` only), INV-07 (CSRF token and exact `Origin`), INV-10 (loopback-only `trusted_proxies`), INV-11 (any doubt refuses to start), INV-14 (log lines never quote the config file, cookies, tokens or raw request paths). The story ticket's requirements and verification table bind in full.

**Never:** sign-in, sessions, header stripping, pages (1.6); stand-in keys or dev stack (1.11); audit writer (1.12); folder listing, path validation, Landlock (1.8); a real change route (E04). No audit, Landlock or stand-in config key. No change to the CI gates, pins or release build. No new dependency.

**Decisions (author, 2026-12-24):**
- `files_port` is required: a config without it is refused. The docs and sample show 8443.
- Keys: `host`, `auth_mode` (required, only `"tailscale"`), `trusted_proxies`, `files_port`; optional `app_port` (443), `app_listen_port` (8080), `files_listen_port` (8443), `read_only` (false); `[groups]` name to logins; `[[folder]]` `name`, `path`; `[[rules]]` `group`, `folder`, `access`.
- The page-check hardening in the ticket's notes moves to story 1.6, which adds the first page.
- (2026-12-25, during review) Shelf refuses a `[[folder]]` whose `path` contains, equals or sits inside the directory holding the config file. Paths are compared as written; links are story 1.8's.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-06 | Bad config | Each bad row of the ticket's table | Exit 1, no listener opened | One ERROR line per problem, naming the key |
| E01-REQ-06, INV-11 | Sample config | AD-3 groups and rules plus the required keys | Starts | — |
| E01-REQ-06 (S1) | Proxies | `10.0.0.5`; `localhost`; `127.0.0.0/8`; `::1` | Refused; refused; refused; accepted | Names `trusted_proxies` |
| E01-REQ-44, INV-11 | Key in other case | `read_only = true` then `Read_Only = false` | Refused (go-toml alone would let the second win) | Names the key |
| E01-REQ-44, INV-14 | Unknown keys; syntax or type error | `read_onyl`, `[[folder]] paht`; `host = "abc` | Refused | Key, line, column; never the parser's text |
| E01-REQ-42 | Mode | 0664, 0666; 0644, 0600 | Refused; starts | Logs the `chmod` |
| E01-REQ-48 | Owner | Shelf's uid; another uid | One WARN then starts; no WARN | — |
| E01-REQ-46 | App port | absent; 443, 9443, 65535; 0, 65536, -1, `"9443"`; equal to `files_port` | 443; accepted; refused; refused | Names `app_port` |
| E01-REQ-46, INV-06 | Host | `https://x`, `x:443`, `a b`, `*.x`, `x;y` | Refused, because `host` goes into the CSP | Names `host` |
| E01-REQ-08 | Files port | Any method and path, including `//x`, `/a/../b`, `OPTIONS *`, app paths with the app `Host`, cookies, identity headers | 404, same body; never a redirect | — |
| E01-REQ-09 | Read-only | `read_only = true`, test change route | Not registered | — |
| INV-03 | Route audit | No access; public but not allowlisted; files route without viewing link; change route on GET; POST not marked as change; change route with no CSRF guard | Audit reports each; startup also refuses | — |
| INV-03 | Route needs sign-in before 1.6 exists | Any non-public route, no authorizer wired | 403 on app, 404 on files | — |
| INV-07 (T3) | CSRF | No, wrong or empty-expected token; `Origin` missing, `null`, repeated, other scheme, host or port | 403, handler not run | — |
| E01-REQ-12, INV-14 (I4) | Request log | Any request, a panicking handler included | One JSON line: request ID, route pattern, status, duration; time in RFC 3339 UTC | Panic: 500; log holds the panic's type, not its value |

</frozen-after-approval>

## Code Map

- `internal/config/doc.go` -- blank go-toml import; replace with the real package. Only here (files directly in the directory) may code call `os.*`, `syscall.Stat_t` and go-toml.
- `internal/fsroot/` -- does not exist; the only other place allowed to open a folder. Story 1.8 extends it.
- `cmd/shelf/main.go` -- placeholder; becomes flags and wiring.
- `web/web.go` -- `StaticHandler()` (does its own 404 and `nosniff`), `StaticPrefix`; reuse, do not change.
- `.golangci.yml`, `deploy/ci/**` -- hash-pinned gates; do not touch. They cover tests too: `os.WriteFile`, `os.Chmod` and `os.ReadFile` fail lint outside `internal/config`. No `testdata/` Go files, no build tags, no `//go:` directive but `embed`. `#nosec` needs a rule and a reason.
- go-toml v2.4.3, probed: `StrictMissingError.Errors[i].Key()/Position()`; `DecodeError.Key()/Position()` name the key on a wrong type and on int overflow, with an empty key on syntax errors; exact duplicate keys are an error; key matching ignores case.
- `net/http` traps: `ServeMux` redirects non-canonical paths before matching; `OPTIONS *` is answered 200 unless `DisableGeneralOptionsHandler`; `ErrorLog` defaults to plain text on stderr; `r.Pattern` is visible to outer middleware only if the same `*Request` is passed on.

## Tasks & Acceptance

**Execution:**
- [x] `internal/config/config.go`, `config_test.go` (replaces `doc.go`) -- `Load(path, euid)` checks regular file, mode and owner on the open descriptor, then `Parse(r)`: the one strict decode, the exact-spelling check, validation, and typed problems (key, line, column, message, no values). Exposes `AppOrigin()`, `FilesOrigin()`.
- [x] `internal/fsroot/fsroot.go`, test -- `Check(dir) error` through `os.OpenRoot`; nothing more.
- [x] `internal/authz/routes.go`, test -- access names, `Route`, `Registry` for the app and files listeners, `Audit()`, and `Handler()`, which rejects non-canonical paths with 404, applies the CSRF guard to change routes and refuses non-public routes with no authorizer.
- [x] `internal/reqlog/reqlog.go`, test -- JSON logger with UTC times; middleware for request ID, one line per request, panic recovery. Holds the log-scrubbing test helper cases.
- [x] `internal/web/web.go`, `csrf.go`, tests -- app routes (`/healthz`, `/static/{name}`), CSP and `nosniff` on every response, CSRF middleware.
- [x] `internal/content/content.go`, test -- files registry with no routes; every request 404.
- [x] `cmd/shelf/main.go`, `run.go`, `run_test.go` -- `-config` flag (default `/config/shelf.toml`); load, check folders, audit both registries, listen on `127.0.0.1`, serve with timeouts, stop on SIGTERM. Covers the startup, integration, slow-header, 2 s and log-scrubbing rows.
- [x] `docs/config.md`, `docs/routes.md` -- the two contracts, with a sample config that a test parses.

**Acceptance Criteria:**
- E01-REQ-11 (OKR-5): WHEN Shelf starts with a valid config, both listeners shall accept connections within 2 s, measured by a test.
- E01-REQ-07: WHEN the release binary runs with the sample config, `/healthz` shall answer 200 and the files port 404, checked by hand on `bin/shelf`.
- INV-15: WHEN the change is pushed, every existing CI gate shall pass with no gate file changed.

## Implementation Notes

- The exact-spelling check decodes the file a second time into a map through the same strict function, so a key in other case is named without a line number.
- Lint bans `syscall` in `cmd/shelf`, so `syscall.SIGTERM` cannot be named there. `main.go` listens to every signal and stops on SIGTERM, SIGINT, SIGHUP and SIGQUIT, picked by name.
- Request log lines leave out the method, because a client can send any text as one.
- A wrong method on an app route answers 405. The files listener answers 404.

## Plan Change Log

- 2026-12-25: the build report raised that a folder at `/` or `/config` would expose `shelf.toml`. The author chose to refuse it now; the decision is in the frozen block. It adds one check in `Load`, so the build was extended in place, not reverted.

## Review Triage Log

Pass 1 (quick lens), 2026-12-25. Verdicts: high 0, medium 3, low 5, false 0, maybe-false 0.

| # | Finding | Verdict | Route | Evidence / action |
|---|---|---|---|---|
| 1 | `stopContext` catches every signal; queued SIGURGs could push out a SIGTERM, and a broken stdout no longer ends the process | low | reject | Real, but needs the reader starved while 16 signals queue. Naming SIGTERM needs `syscall`, which lint bans in `cmd/shelf`; the fix is a gate change or a helper package |
| 2 | A flush bypasses `recorder.status`: flush then panic appends a 500 body to a started 200 and logs 500 | medium | patch | `Unwrap` reaches the real writer. Added `FlushError`, with a test |
| 3 | App 404 and 405 pages carry no request ID | low | defer (note on 1.6) | True, but error pages are E01-REQ-22, story 1.6. Ticket note added there |
| 4 | Owner warning tells a root Shelf to `chown root` a root-owned file | medium | patch | The warning could never clear. euid 0 now gets its own fix, with a test |
| 5 | `docs/config.md` leaves out limits that `validate` enforces | medium | patch | It is the contract later epics use. Limits added |
| 6 | `fsroot.Check` hangs if a folder path is a FIFO | low | reject | Nobody points a folder at a FIFO by accident, no port opens while it hangs, and the fix adds a guard |
| 7 | Listeners shut down one after the other on one 5 s budget | low | patch | Both `Shutdown` calls now run together |
| 8 | `TestFilesPortIsAlways404` skips `*` for a wrong reason | low | patch | The request does reach the handler. Skip dropped; 404 for every method |

## Design Notes

- **CSRF token travels in the `X-CSRF-Token` header only.** htmx sends it with `hx-headers`. Reading a form field risks `ParseMultipartForm` temp files outside `fsroot` (known gap in `docs/ci-gates.md`). The expected token comes from a lookup function that 1.6 supplies from the session; with none, every change is refused.
- **`internal/reqlog` is not in the spine's module table.** Both listeners need request IDs and logging, and neither may import the other.
- **`Audit()` runs in tests and at startup**, so a bad route fails CI and also cannot serve.
- **Startup tests take the loader as a function**, because lint bars `cmd/shelf` tests from writing files. File mode and owner are tested in `internal/config` against real files.
- Limits: read-header 5 s, read 30 s, write 60 s, idle 120 s, headers 32 KiB. Media routes (E02) raise the write limit per route with `http.ResponseController`.

## Verification

**Commands:**
- `CGO_ENABLED=0 GOFLAGS=-mod=readonly go vet ./... && go test ./...` -- pass
- `go test -race ./...` with cgo, if a C compiler is present -- pass
- `~/go/bin/golangci-lint run -c .golangci.yml ./...` -- 0 issues
- `PATH=$PATH:~/go/bin deploy/ci/check-lint-gates.sh` -- every line `ok`
- `~/go/bin/govulncheck ./...` -- none
- `deploy/ci/build-release.sh bin/shelf && deploy/ci/check-release-build.sh bin/shelf` -- pass on a clean tree

**Manual checks:**
- Run `bin/shelf -config` with each bad config, a misspelt key and a bad `app_port` included, and see it refuse; run it with the sample and see `/healthz` 200 and the files port 404.
- Before story 1.6: security review of `docs/config.md` (ticket note).
