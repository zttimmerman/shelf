---
id: 6
type: story
title: "A listed account signs in and sees only its permitted folders"
parent: epic-sign-in-and-browse
covers: [E01-REQ-13, E01-REQ-14, E01-REQ-15, E01-REQ-16, E01-REQ-17, E01-REQ-18, E01-REQ-19, E01-REQ-20, E01-REQ-21, E01-REQ-22, E01-REQ-40, E01-REQ-49, E01-REQ-50, E01-REQ-51, E01-REQ-52, E01-REQ-53]
okrs: []
invariants: [INV-03, INV-06, INV-08, INV-10, INV-13, INV-14]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [2, 4, 5]
refined: false
hitl: false
risk: high
---

# A listed account signs in and sees only its permitted folders

## Description

In the docker-compose dev stack, Shelf turns trusted identity headers into a server-side session and shows a home page listing only the folders the account's groups are granted. Unlisted, missing, forged and changed identities are refused, and every sign-in event is audited to a rotating file and to stdout. It builds the identity stand-in and the release exclusion checks that prove production never holds it, and writes the audit entry format contract as a doc.

## Requirements

- **E01-REQ-13 — Listed account signs in:** WHEN a request from a trusted proxy names a login listed in a configured group, Shelf shall create a server-side session for that login.
- **E01-REQ-13 — Cookie:** WHEN Shelf creates a session, Shelf shall set a `__Host-` cookie with `HttpOnly; Secure; SameSite=Lax; Path=/` (INV-08).
- **E01-REQ-13 — Session ID:** Shelf shall make each session ID from 256 bits of `crypto/rand`.
- **E01-REQ-13 — No prompt:** WHEN a listed account's session has ended, Shelf shall create a new session on the next request without asking the user anything (AD-5).
- **E01-REQ-14 — Unlisted account:** IF the identity header names a login in no configured group, THEN Shelf shall answer 403 with a generic error page.
- **E01-REQ-15 — Missing identity:** IF an app request has no identity header after proxy filtering, THEN Shelf shall answer 403 with a generic error page.
- **E01-REQ-15 — Untrusted peer:** IF identity or `X-Forwarded-*` headers arrive from a peer outside `trusted_proxies`, THEN Shelf shall remove them before any handler runs (INV-10).
- **E01-REQ-16 — Identity change:** IF a request's identity differs from its session's login, THEN Shelf shall end that session.
- **E01-REQ-16 — Identity change refused:** IF a request's identity differs from its session's login, THEN Shelf shall not serve the request from that session.
- **E01-REQ-17 — New session ID:** WHEN Shelf creates a session, Shelf shall issue a new ID and ignore any session ID the request carried (S4).
- **E01-REQ-18 — Idle limit:** IF a session has had no activity for 1 hour, THEN Shelf shall end it.
- **E01-REQ-18 — Absolute limit:** IF a session is 12 hours old, THEN Shelf shall end it.
- **E01-REQ-18 — Activity hook:** The session module shall expose the activity call that files-port requests use in E02 (viewing links ADR).
- **E01-REQ-19 — Permitted folders:** WHEN a signed-in account opens the home page, Shelf shall list exactly the named folders its groups' rules grant.
- **E01-REQ-19 — Union of rules:** WHEN an account is in several groups, Shelf shall grant the union of their rules (AD-3).
- **E01-REQ-19 — No rule, no access:** IF an account's groups match no rule, THEN Shelf shall show a home page with no folders.
- **E01-REQ-20 — Unpermitted folder:** IF an account requests `/browse/{folder}` for a folder its rules do not grant, THEN Shelf shall answer 404.
- **E01-REQ-20 — Unknown folder:** IF an account requests `/browse/{folder}` for a folder the config does not define, THEN Shelf shall answer the same 404.
- **E01-REQ-21 — Sign-in audit:** WHEN Shelf creates a session, Shelf shall write one audit line with timestamp, request ID, login, source IP, action and result.
- **E01-REQ-21 — Refusal audit:** WHEN Shelf refuses an identity, Shelf shall write one audit line with result `refused`.
- **E01-REQ-21 — Source IP:** Shelf shall take the audit source IP from `X-Forwarded-For` only when the peer is a trusted proxy (INV-10).
- **E01-REQ-21 — Two copies:** WHEN Shelf writes an audit entry, Shelf shall write it to the live audit file and as one `msg` `audit` stdout line (INV-13).
- **E01-REQ-21 — Append-only:** Shelf shall open the live audit file only as `O_WRONLY|O_APPEND|O_CREATE`, adding `O_EXCL` only on the first open after a rotation.
- **E01-REQ-21 — No rewrite:** Shelf shall never truncate, seek in, rewrite or rename a rotated audit file.
- **E01-REQ-51 — Audit files:** Shelf shall keep `audit.jsonl` and rotated `audit-NNNNNN.jsonl` files, mode 0600, in one audit directory of mode 0700 under `/config`.
- **E01-REQ-51 — Through state:** Shelf shall reach every audit file through an `os.Root` on the audit directory, by fixed names only (INV-01).
- **E01-REQ-51 — Size trigger:** IF the live file is non-empty and the next line would take it past 10,485,760 bytes, THEN Shelf shall rotate before writing.
- **E01-REQ-51 — Numbering:** Shelf shall number each rotated file one above the highest number present, zero-padded to at least 6 digits.
- **E01-REQ-51 — Order by number:** Shelf shall order and prune rotated files by their number, never by clock or modification time.
- **E01-REQ-51 — Retention:** WHEN Shelf rotates, Shelf shall delete rotated files beyond the newest 9, lowest number first.
- **E01-REQ-51 — Prune logged:** WHEN Shelf deletes a rotated file, Shelf shall log the file's name to stdout.
- **E01-REQ-51 — Rotation steps:** Shelf shall rotate under the writer's one mutex in the audit ADR's order: sync, rename, exclusive open, directory sync, prune, write.
- **E01-REQ-51 — Entry limit:** IF an entry exceeds 65,536 bytes, THEN Shelf shall refuse it in the file and still write its stdout copy.
- **E01-REQ-51 — Torn line:** IF the live file does not end in `\n` at startup or after a failed write, THEN Shelf shall start the next line with `\n`.
- **E01-REQ-51 — Fresh file:** WHEN Shelf rotates, Shelf shall drop any pending leading `\n`, so a new live file never starts with a blank line.
- **E01-REQ-52 — Fail open:** IF an audit file step fails, THEN Shelf shall let the action proceed and log a stdout error line with the request ID and step.
- **E01-REQ-52 — Retry:** WHEN the next entry arrives after a failed file step, Shelf shall retry that step before writing the entry.
- **E01-REQ-52 — No resend:** Shelf shall not write a failed entry to the file again after its stdout copy stands as the record.
- **E01-REQ-52 — Guard:** IF both the file write and the stdout copy fail, THEN Shelf shall fail the action with the generic error and create no session.
- **E01-REQ-52 — Checked stdout:** Shelf shall write the stdout audit copy by calling the handler's `Handle` directly and keeping its error.
- **E01-REQ-52 — One stdout handler:** Shelf shall write every stdout line through one shared `slog` JSON handler, deriving others only through `WithAttrs` and `WithGroup`.
- **E01-REQ-53 — Startup lock:** WHEN Shelf starts, Shelf shall take an exclusive non-blocking `flock` on the audit lock file and hold it until exit.
- **E01-REQ-53 — Lock held elsewhere:** IF another process holds the audit lock, THEN Shelf shall open no audit file except the lock file.
- **E01-REQ-53 — Startup failure:** IF an audit startup step fails, THEN Shelf shall log one error line naming the step and start with file auditing off.
- **E01-REQ-53 — Recovery:** WHEN a retried audit setup succeeds, Shelf shall turn file auditing back on and log one stdout line saying so.
- **E01-REQ-22 — Generic errors:** IF a request fails, THEN Shelf shall show a short message with the request ID and log the details server-side.
- **E01-REQ-22 — CSP:** Shelf shall send the amended INV-06 CSP, with the exact files origin built from config, on every app page.
- **E01-REQ-22 — Logins escaped:** WHEN a page shows a login or folder name, Shelf shall escape it through `html/template` (I3).
- **E01-REQ-40 — Dev stack:** WHEN a developer runs the docker-compose stack, the stack shall start Shelf with the identity stand-in and sample folders.
- **E01-REQ-40 — Dev config:** The dev config shall pass story 5's validation with `host = "localhost"`, `files_port = 8443` and `trusted_proxies = ["127.0.0.1"]`.
- **E01-REQ-40 — Dev Shelf build:** The dev stack shall run `cmd/shelf` built by story 5's release build command from a dev-only build file in `deploy/dev/`.
- **E01-REQ-40 — Build context:** The root `.dockerignore` shall list `deploy/dev/`.
- **E01-REQ-40 — Stand-in config refused:** IF a config holds `dev_identity`, a `[standin]` table or `standin_login`, THEN Shelf shall refuse to start and name the key (X-6, X-7).
- **E01-REQ-49 — Own module:** The stand-in shall live in its own Go module at `deploy/dev/standin/` that imports only the standard library.
- **E01-REQ-49 — Shared namespace:** The dev compose file shall run the stand-in with `network_mode: "service:shelf"`.
- **E01-REQ-49 — Host ports:** The dev compose file shall publish the app and files ports on the host's `127.0.0.1` only, declared on the `shelf` service.
- **E01-REQ-49 — Strip identity:** The stand-in shall delete each client header the stand-in ADR lists, matched case-insensitively with `_` read as `-`.
- **E01-REQ-49 — Forwarded headers:** The stand-in shall replace client `Forwarded` and `X-Forwarded-*` headers with its own values, as Serve sets them.
- **E01-REQ-49 — Login from settings:** The stand-in shall set `Tailscale-User-Login` and `Tailscale-User-Name` from `STANDIN_LOGIN` and `STANDIN_NAME`, never from the request.
- **E01-REQ-49 — Host kept:** The stand-in shall forward the client's `Host` header unchanged to its backend on `127.0.0.1`.
- **E01-REQ-49 — Bad settings:** IF `STANDIN_LOGIN` is empty or a backend host is not `127.0.0.1`, THEN the stand-in shall refuse to start.
- **E01-REQ-49 — Bind address:** IF `STANDIN_BIND` is loopback or unspecified, or unset without exactly one non-loopback IPv4 address, THEN the stand-in shall refuse to start.
- **E01-REQ-49 — HTTPS:** The stand-in shall serve HTTPS with a self-signed `localhost` certificate made in memory at each start and never stored.
- **E01-REQ-49 — Marker:** WHEN the stand-in starts, the stand-in shall print `SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION`.
- **E01-REQ-49 — Module gates:** WHEN the stand-in module imports `os/exec` or a non-standard package, or `go vet` or `govulncheck` reports a finding, CI shall fail.
- **E01-REQ-50 — Exclusion script:** CI shall run `deploy/ci/check-release-exclusion.sh` with the stand-in ADR's checks X-0 to X-2, X-4 to X-6 and X-10 on every build.
- **E01-REQ-50 — Release binary:** The script shall run its binary checks on the binary built by story 5's release build command, never a test build.
- **E01-REQ-50 — No workspace:** IF a `go.work` file exists anywhere in the checkout, THEN check X-0 shall fail.
- **E01-REQ-50 — No silent skip:** IF a check cannot run, THEN the script shall print `FAIL` for that check.
- **E01-REQ-50 — Run every check:** WHEN a check fails, the script shall run the remaining checks and then exit non-zero.
- **E01-REQ-50 — Self-test:** IF the script passes any of X-10's four deliberately wrong builds, THEN CI shall fail.

## Invariants & Boundaries

- Binding invariants: `INV-03` (deny by default), `INV-06` (CSP, templating), `INV-08` (sessions), `INV-10` (trusted proxies), `INV-13` (audit), `INV-14` (no leaked secrets)
- Threat rows and their negative tests here: S1, S4, S5 (stand-in excluded from release builds), S7, E3, I1, I3, I4, R2.
- Contract written here: the audit entry format and the audit file layout, as a doc under `docs/`.
- Must not change: the config contract from story 5, except the stand-in key examples it already refuses; the files listener stays 404-only.
- Must not add: any stand-in code, flag, route, environment variable or config key in Shelf's module; any committed `go.work`; any audit config key. Fail closed stays a future audit option (audit rotation ADR).
- Production image checks X-8 and X-9 and the production Dockerfile are story 7's.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-13 | Trusted peer, listed login | Session created; `__Host-` cookie with the four attributes; home page 200 | Integration test |
| E01-REQ-14 (S7) | Trusted peer, unlisted login; login from a shared-in tailnet | 403 generic page; no cookie; refusal audit line | Negative test per case |
| E01-REQ-15 (S7) | Trusted peer, no identity header (tagged device) | 403; refusal audit line | Negative test |
| E01-REQ-15 (S1) | Listed login header from an untrusted peer address | Header removed; 403 | Integration test with two source addresses |
| E01-REQ-16 | Session for login A, request with login B | Session ended; request not served as A | Negative test |
| E01-REQ-17 (S4) | Request with an attacker-chosen session cookie | New ID issued; chosen ID never becomes valid | Negative test |
| E01-REQ-18 | Fake clock: 59 min idle; 61 min idle; 12 h with steady activity; activity call every few seconds past 61 min | Active; ended; ended; active | Unit test with fake clock |
| E01-REQ-13 | Session ended by restart or timeout, next request with a listed login | New session, no prompt, page 200 | Integration test |
| E01-REQ-19 (I1) | AD-3 sample config: alice (admins), bob (family), carol (no group) | alice sees `media`; bob sees `media`; carol is refused | Table test |
| E01-REQ-19 | dave in admins and family | Union of both groups' rules | Table test |
| E01-REQ-19 (E3) | Account whose groups match no rule | Home page with no folders | Negative test |
| E01-REQ-20 (I1) | bob requests a folder only admins may see; anyone requests an undefined folder | Same 404 for both | Negative test |
| E01-REQ-21 (R2) | One sign-in and one refusal | Two JSON lines with every INV-13 field, times in RFC 3339 UTC; file opened `O_APPEND` | Audit test |
| E01-REQ-21 (R2) | Live fd's `/proc/self/fdinfo` flags at startup and after a rotation | `O_WRONLY` and `O_APPEND` bits set, `O_RDWR` clear; bits checked one by one | Test in `internal/state` |
| E01-REQ-21 | One sign-in | One file line and one stdout `msg` `audit` line with the same fields | Audit test |
| E01-REQ-51 | Live file exactly at the limit (a smaller test limit is allowed); then one more entry | No rotation; then rotation first, entry is the new file's first line | Audit test |
| E01-REQ-51 (R2) | Concurrent writers across many rotations; snapshot of the live file before a rotation | Every request ID exactly once; every line parses; snapshot is a prefix of the rotated file | Audit test |
| E01-REQ-51 | Many rotations | Exactly 9 rotated files, the newest numbers; total bytes never over 10 × the limit after any write | Audit test |
| E01-REQ-51 | Entry of 64 KiB; entry of 64 KiB + 1 | Written; refused by the file, stdout copy and error line written, action goes ahead | Audit test |
| E01-REQ-51 | Startup on a file ending mid-line; a torn file whose size, pending `\n` and entry cross the limit | Next entry on its own line; rotates first, fresh file starts with the entry | Audit test |
| E01-REQ-51 | Directory holding `audit-999999.jsonl` | Next rotation is `audit-1000000.jsonl`; pruning still by number | Audit test |
| E01-REQ-52 | Injected failure at pre-rename sync, rename, open, directory sync, prune, write | No file line; one stdout copy; one error line with request ID and step; session created; next entry reaches the file | Fault-injection test per step |
| E01-REQ-52 | Injected failure of the sync after the write | Line in the file once; one stdout copy; one error line; session created | Fault-injection test |
| E01-REQ-52 | Failed post-rotation open, then a stray `audit.jsonl` appears | Retry appends to the stray file; never truncates it | Fault-injection test |
| E01-REQ-52 | Stdout writer fails alone; file and stdout both fail | Session created with the file line; no session and the generic error page | Fault-injection test |
| E01-REQ-52 | Concurrent large audit lines and ordinary log lines | Every stdout line parses as one JSON object | Concurrency test |
| E01-REQ-53 | Audit lock held by a second process; then released | File auditing off, one `lock` error line, nothing written in the audit directory, stdout copies written; next entry reaches the file with one "on again" line | Two-process test |
| E01-REQ-53 | Injected failure of each startup step (lock, open, last-byte read, rotation, prune); unwritable audit directory | Starts with file auditing off, one error line naming the step; next entry after the fix reaches the file; lock stays held | Startup test |
| E01-REQ-49 (S1) | Client sends each listed identity header in mixed case and `_` spellings, plus forged `Forwarded` and `X-Forwarded-*` | Backend sees only `STANDIN_LOGIN`, the stand-in's forwarded values and a `127.0.0.1` peer | Stand-in module test |
| E01-REQ-49 | Empty `STANDIN_LOGIN`; backend `10.0.0.5`; `STANDIN_BIND` `127.0.0.1`, `0.0.0.0`, `::`; unset with two addresses | Stand-in refuses to start each time | Stand-in module test |
| E01-REQ-49 | Stand-in module fixture importing `os/exec` or a non-standard package | CI fails | CI lint fixture |
| E01-REQ-50 (S5) | Release build of a clean tree | X-0, X-1, X-2, X-4, X-5, X-6 print `ok`; script exits 0 | CI |
| E01-REQ-50 (S5) | X-10 wrong builds: `require` and `replace` with an import; `go.work` with an import; `-tags devstandin`; no `-trimpath` and no `-s -w` | Script fails on each, naming the stand-in, the `go.work`, the tag or the missing flag | CI self-test |
| E01-REQ-50 | A check forced to error, then a later check that fails | `FAIL` for both; every check ran; non-zero exit | CI self-test |
| E01-REQ-21 (INV-10) | Untrusted peer sends `X-Forwarded-For: 1.2.3.4` | Audit source IP is the peer, never 1.2.3.4 | Negative test |
| E01-REQ-22 (I4) | Forced handler error | Page with request ID only; details in the log; no cookie in the log | Negative test |
| E01-REQ-22 (I3) | Folder and login names holding `<script>` | Escaped in the page; CSP header exact | Template and CSP header test |
| E01-REQ-40 | `docker compose up` | Shelf reachable at `https://localhost` with the stand-in login; stand-in prints the marker | Manual run |
| E01-REQ-40 (S1) | Another container on the compose network dials Shelf's app listener port with a forged identity header | Connection refused; no audit line, because the request never reaches Shelf | Manual run |
| E01-REQ-40 (S5) | `TestConfigRefusesStandInKeys` (X-7) and X-6 on the release binary: `dev_identity = true`; `[standin]` with `login`; `standin_login` | Refuses each, naming the key; no listener opens | Unit test and CI |

Verify: in the dev stack, sign in as a listed login and see exactly its permitted folders, with one audit line in the file and its copy on stdout; recreate the stand-in with an unlisted login and see 403 with one refusal line; send a forged header from another container to Shelf's app listener port and see connection refused, with no audit line, because it never reaches Shelf.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3, AD-5), section Consistency conventions (Errors, Audit)
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md, section Decision
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md (session limits, activity hook)
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, sections Decision, Negative tests and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md, sections Decision and Confirmation
- security — docs/security-invariants.md, INV-03, INV-06, INV-08, INV-10, INV-13, INV-14
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Key request flows (Sign-in)

## Notes

- High risk: one check beyond the criteria — a security review of the identity and session code against the Sign-in flow in the threat model before merge.
- No UX design: the home page is a plain, server-rendered list that works on a phone (epic Decision, 2026-12-22).
- The security review also checks that the exclusion script runs on the release build, not only a test build (stand-in ADR, Confirmation).
- Refined 2026-12-23: carries the follow-ups for this story from the stand-in ADR (E01-REQ-40, E01-REQ-49, E01-REQ-50) and the audit rotation ADR (E01-REQ-21, E01-REQ-51 … E01-REQ-53), with INV-13 as amended.
- Open question: the audit directory's path. See the epic's Source conflict line on `/config/audit/` and the Landlock state directory; E01-REQ-51 stays neutral until it is settled.
- Size: too big for one review; the refinement report proposes a split.
