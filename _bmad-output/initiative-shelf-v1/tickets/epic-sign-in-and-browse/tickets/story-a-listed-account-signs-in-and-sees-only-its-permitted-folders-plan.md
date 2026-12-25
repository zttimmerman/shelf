---
title: 'A listed account signs in and sees only its permitted folders'
type: feature
ticket: '6'
created: '2026-12-25'
status: built
baseline_revision: 'c3bc6a6aa0e17df83df003d400c725086b841da6'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-13, E01-REQ-14, E01-REQ-15, E01-REQ-16, E01-REQ-17, E01-REQ-18, E01-REQ-19, E01-REQ-20, E01-REQ-21, E01-REQ-22, E01-REQ-52; INV-03, INV-06, INV-08, INV-10, INV-13, INV-14

**Problem:** Shelf has a config, a route registry, an audit writer and a dev stack, but nobody can sign in: every route that is not public answers 403, and there are no pages.

**Approach:** Turn the Tailscale login header from a trusted proxy into an in-memory session, check every non-public route against the config's groups and rules, and audit each sign-in and refusal. Add a home page listing the account's folders, and one generic error page for every app error.

## Boundaries & Constraints

**Always:**
- INV-03: deny by default. Only `internal/authz` decides what a login may do; folders are chosen by configured name.
- INV-06: every HTML response comes from `web.RenderPage`, with the exact CSP.
- INV-08: session IDs are 256 bits from `crypto/rand`, server-side only, with limits enforced on the server.
- INV-10: identity and forwarding headers from a peer outside `trusted_proxies` are removed before any handler runs.
- INV-13: write the audit entry before creating the session. If the writer returns an error, create nothing.
- INV-14: no cookie, session ID, CSRF token or error detail in a log line or response body.
- The request, its session and its identity must agree on every request, not only at sign-in.

**Never:**
- No listing of a folder's contents, path handling or `fsroot` change (1.8), and no search (1.9).
- No logout or login route, rate limit, session file, new config key or new dependency.
- No viewing links or link IDs (E02); only the activity call they will use.
- No stand-in code or setting in Shelf's module. No change to the config contract, the audit format or the files listener's fixed 404.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-13 | Sign in | Trusted peer, listed login, no cookie | 200; `__Host-session` cookie with `HttpOnly; Secure; SameSite=Lax; Path=/`; one `sign-in`/`ok` audit entry | — |
| E01-REQ-13 | Session gone | Old cookie after a restart or timeout | New session, 200, no prompt | — |
| E01-REQ-14 (S7) | Unlisted login | Trusted peer; also a login from a shared-in tailnet | 403 page, no cookie, one `sign-in`/`refused` entry | — |
| E01-REQ-15 (S7) | No identity | Header absent, empty, repeated or malformed | 403 page, no cookie, `refused` entry with empty `sub` | — |
| E01-REQ-15, E01-REQ-21 (S1) | Untrusted peer | Listed login and `X-Forwarded-For: 1.2.3.4` | Headers removed; 403; audit source IP is the peer | — |
| E01-REQ-16 | Identity change | A's cookie, B's login | A's session ends. B listed: new session, served as B. B unlisted or missing: 403 | — |
| E01-REQ-17 (S4) | Fixation | Attacker-chosen cookie | New ID; the chosen one never works | — |
| E01-REQ-18 | Limits | 59 min idle; 60 min idle; 12 h old with activity; activity calls past 61 min | Active; ended; ended; active | — |
| E01-REQ-19 (E3) | Home page | Several groups; no rule | Union of rules, in config order; "No folders" text | — |
| E01-REQ-20 (I1) | Folder not granted or not defined | `GET /browse/{folder}` | The same 404 page, apart from the request ID | — |
| E01-REQ-22 (I4) | Handler error or panic | Any app route | HTML page with status text and request ID | Details only in the log, under that ID |
| E01-REQ-22 | Unknown route, wrong method, unknown static file | App listener | 404 or 405 page with request ID; `Allow` kept on 405 | — |
| E01-REQ-22 (I3) | Markup in names | Login or folder holding `<script>` | Escaped; link still opens the folder | — |
| E01-REQ-52 | Audit writer fails | Listed login | 500 page; no session, no cookie | Logged under the request ID |

</frozen-after-approval>

## Code Map

- `internal/authz/routes.go` -- `Options.Authorize` is the hook for sign-in; `guard` runs it before CSRF. `Handler` uses `http.NotFound` and ServeMux's own 405 on the app listener; replace both there, keep files' fixed 404.
- `internal/reqlog/reqlog.go` -- `Error` is the one error answer; `Middleware` owns the request ID and panic recovery. The mux must get the same `*http.Request` that `Middleware` passes down, or the logged route is lost: change headers in place.
- `internal/web/web.go` -- `Options`, `Routes`, `Headers` (CSP). `csrf.go`: `TokenFunc` needs the session's token.
- `internal/audit/audit.go` -- `Writer.Write(Entry) error`; use as is.
- `internal/config/config.go` -- `Groups`, `Folders`, `Rules`, `TrustedProxies` (already unmapped loopback); do not change.
- `cmd/shelf/run.go` -- wiring. `audit.Open` must now come before `web.Handler`, but stay after the config and folder checks (a test checks a refused start makes no audit folder).
- `web/web.go`, `web/web_test.go` -- `RenderPage`, page loading from `templates/pages/`, `StaticHandler`'s plain 404/405, and the regex page check to replace.
- `deploy/dev/standin/main.go` -- reference only: the headers Serve sends. Serve encodes a non-ASCII login (RFC 2047).
- `deploy/ci/check-dev-stack.sh` -- both modes get sign-in checks.

## Tasks & Acceptance

**Execution:**
- [x] `internal/authz/grants.go`, `grants_test.go` -- groups and rules from config: is a login listed, may it view or modify a folder, which folders it may view. Modify includes view.
- [x] `internal/identity/identity.go`, `identity_test.go` -- header filter by peer address; login (exactly one well-formed value) and source IP readers.
- [x] `internal/session/session.go`, `session_test.go` -- in-memory store with an injected clock: create, resume for a login (ends the session on a mismatch, counts as activity), activity call, expiry with a sweep on create. Each session also holds a CSRF token.
- [x] `internal/reqlog/reqlog.go`, `reqlog_test.go` -- let a listener supply its error page; `Error` and panics use it, plain text without one.
- [x] `internal/authz/routes.go`, `routes_test.go` -- app 404 and 405 go through `reqlog.Error`.
- [x] `web/web.go`, `web/templates/pages/{home,folder,error}.html`, `web/static/shelf.css` -- pages usable on a phone. `RenderPage` sets status, `text/html` and `Cache-Control: no-store`, and is the only place that does. Static errors use `reqlog.Error`.
- [x] `web/pagecheck/pagecheck.go`, `pagecheck_test.go`, `web/web_test.go` -- a quote-aware page check used only by tests (review rows 17-23): tags split as a browser does; ban `<base>`, `<iframe>`, `<object>`, `<embed>`, `<meta http-equiv>`, script URLs and any `<link>` outside `/static/`; `htmx-config` first on every page. A page with no sample data fails the test.
- [x] `internal/web/auth.go`, `pages.go`, `web.go` and tests -- the authorizer, home and folder handlers, error page and CSRF lookup. A test requests every registered route and fails if one has no sample request, or if any HTML response fails the page check.
- [x] `cmd/shelf/run.go`, `run_test.go` -- wiring; end-to-end sign-in, restart, and a second source address (`127.0.0.2`) as the untrusted peer.
- [x] `deploy/ci/check-dev-stack.sh` -- alice sees exactly her folders, with one audit line in the file and on stdout; an unlisted login gets 403 and one refusal line; a refused connection adds none.
- [x] `docs/routes.md`, `docs/audit.md`, `docs/config.md`, `docs/dev-stack.md`, `docs/ci-gates.md` -- sign-in, sessions, new routes, audit values, exact login matching.

**Acceptance Criteria:**
- E01-REQ-18: The session module shall expose one activity call that extends the idle limit and never the 12-hour limit.
- E01-REQ-21: WHEN requests continue in an active session, Shelf shall write no further audit entry.
- E01-REQ-22: Shelf shall send the exact INV-06 CSP on every app response, errors included.
- INV-03: IF a route needs `view` or `modify` and its path names no folder, THEN Shelf shall answer 404.
- INV-14: The log test shall find no cookie, session ID or CSRF token in any log line after a real sign-in.

## Implementation Notes

- A login that is not printable ASCII counts as malformed: Serve encodes every other one. The source IP is the last `X-Forwarded-For` address.
- If the audit write fails on a refusal, the answer stays 403 and the failure is logged.
- The page check also rejects comments, SVG and MathML, so inline SVG icons need a deliberate change there.
- 2026-12-25: the security review the ticket asks for was done by a separate reviewer, by inspection, against the threat model's Sign-in flow. It found every step upheld and nothing that blocks the merge. Its findings are in the triage log.
- `check-dev-stack.sh` ran with `--local` only. Its Docker mode first runs in CI.

## Plan Change Log

## Review Triage Log

Pass 1, 2026-12-25: the quick lens (Q) and the security review (S). 0 high, 2 medium, 7 low, 1 false.

| Finding | Verdict | Route | Evidence |
|---|---|---|---|
| Q1, S1: another site's page can make a listed user's browser create sessions and false `ok` entries | medium | patch | Lax keeps the cookie off a cross-site subrequest, but Serve adds the login, so `signIn` recorded and created each time. Now 403 before either, unless the request opens a page |
| Q1b: the authorizer runs before the CSRF guard, so a cross-site form POST to a change route would replace the session cookie | low | defer | No change route exists until E04 |
| Q2, S note: the limits stop while the host sleeps | medium | patch | `time.Now` keeps a monotonic reading, which Linux stops in suspend. Now stripped |
| Q3: a failure of the error page itself is not logged | low | reject | The template is embedded and tested, and `fail` has already logged the first cause. Logging it needs a logger in `reqlog.Error` |
| Q4: `TestAuditFailure` does not check that no session was made | low | patch | It checked the cookie only. Now asserted |
| Q5: the `Grants` comment is false | low | patch | `Resume` compares logins. Comment corrected |
| Q6: the security review is not recorded | false | reject | It was running at the time; recorded above |
| S2: another account's cookie leaves no distinct trace | low | reject | True, but no access is gained, and the plan settled the audit values. Needs a new result or log line |
| S note: Shelf does not check `Host`, so DNS rebinding could forge a login if it ran outside its container | low | reject | AD-2 puts only `tailscaled` and Shelf in the container |
| S note: the files listener does not filter identity headers | low | defer | It has no routes and reads no headers until E02 |

## Design Notes

- **`/browse/{folder}` for a permitted folder** shows a page with only the folder's name and a link home. 1.8 adds the listing. Without it, REQ-20's 404 could not be told from a missing route.
- **Identity change to a listed login** signs the new one in on the same request: the threat model refuses the old session, and REQ-13 says a listed login gets one. It adds a `sign-in` entry for the new login.
- **Unknown addresses and `/favicon.ico`** get 404 with no sign-in and no audit entry, as no route declared an access. This only reveals which routes exist, which is public.
- **Every refused request writes an entry**, as REQ-21 says. A refused tailnet user who keeps asking can therefore push older entries out of the 100 MiB of audit files. Not limited here; stdout keeps its copy.
- **Logins match exactly**, including case. A non-ASCII login must be written in the config as Serve sends it (encoded); decoding could let one login pass for another.
- **Folder links** are built with `url.PathEscape`: `html/template` leaves `?` and `#` in a path alone.
- **Error pages through `reqlog`** keep one `Error` call for CSRF, 404, 405 and panics.

## Verification

**Commands:**
- `go vet ./... && go test -race ./...` -- expected: pass
- `golangci-lint run -c .golangci.yml ./...` -- expected: no issues
- `deploy/ci/check-lint-gates.sh` -- expected: every check ok
- `deploy/ci/build-release.sh bin/shelf && deploy/ci/check-release-build.sh bin/shelf && deploy/ci/check-release-exclusion.sh bin/shelf` -- expected: every check ok, on a committed tree
- `deploy/ci/check-dev-stack.sh --local` -- expected: every check ok; CI runs the Docker mode

**Manual checks (if no CLI):**
- Security review of the identity and session code against the threat model's Sign-in flow, before merge (ticket note).
