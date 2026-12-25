---
id: 6
type: story
title: "A listed account signs in and sees only its permitted folders"
parent: epic-sign-in-and-browse
covers: [E01-REQ-13, E01-REQ-14, E01-REQ-15, E01-REQ-16, E01-REQ-17, E01-REQ-18, E01-REQ-19, E01-REQ-20, E01-REQ-21, E01-REQ-22, E01-REQ-52]
okrs: []
invariants: [INV-03, INV-06, INV-08, INV-10, INV-13, INV-14]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [11, 12]
refined: true
hitl: false
risk: high
---

# A listed account signs in and sees only its permitted folders

## Description

In the docker-compose dev stack, Shelf turns trusted identity headers into a server-side session and shows a home page listing only the folders the account's groups are granted. Unlisted, missing, forged and changed identities are refused, and every sign-in event is audited through story 12's writer, in the dev stack from story 11.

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
- **E01-REQ-52 — Guard at sign-in:** IF the audit writer reports that the action must fail, THEN Shelf shall create no session and show the generic error page.
- **E01-REQ-22 — Generic errors:** IF a request fails, THEN Shelf shall show a short message with the request ID and log the details server-side.
- **E01-REQ-22 — CSP:** Shelf shall send the amended INV-06 CSP, with the exact files origin built from config, on every app page.
- **E01-REQ-22 — Logins escaped:** WHEN a page shows a login or folder name, Shelf shall escape it through `html/template` (I3).

## Invariants & Boundaries

- Binding invariants: `INV-03` (deny by default), `INV-06` (CSP, templating), `INV-08` (sessions), `INV-10` (trusted proxies), `INV-13` (audit), `INV-14` (no leaked secrets)
- Threat rows and their negative tests here: S1, S4, S7, E3, I1, I3, I4, R2 (sign-in events reach the audit log).
- Must not change: the config contract from story 5; the stand-in and exclusion checks from story 11; the audit writer and entry format from story 12; the files listener stays 404-only.
- Must not add: any stand-in code, flag, route, environment variable or config key in Shelf's module.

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
| E01-REQ-21 (INV-10) | Untrusted peer sends `X-Forwarded-For: 1.2.3.4` | Audit source IP is the peer, never 1.2.3.4 | Negative test |
| E01-REQ-22 (I4) | Forced handler error | Page with request ID only; details in the log; no cookie in the log | Negative test |
| E01-REQ-52 | Audit writer forced to report that the action must fail, listed login | No session; no cookie; generic error page | Negative test |
| E01-REQ-22 (I3) | Folder and login names holding `<script>` | Escaped in the page; CSP header exact | Template and CSP header test |

Verify: in the dev stack, sign in as a listed login and see exactly its permitted folders, with one audit line in the file and its copy on stdout; recreate the stand-in with an unlisted login and see 403 with one refusal line; send a forged header from another container to Shelf's app listener port and see connection refused, with no audit line, because it never reaches Shelf.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2, AD-3, AD-5), section Consistency conventions (Errors, Audit)
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md, section Decision
- decision — _bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md (session limits, activity hook)
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, section Negative tests (the dev stack's manual checks)
- decision — _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md, section Failure rule (the guard)
- security — docs/security-invariants.md, INV-03, INV-06, INV-08, INV-10, INV-13, INV-14
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Key request flows (Sign-in)

## Notes

- High risk: one check beyond the criteria — a security review of the identity and session code against the Sign-in flow in the threat model before merge.
- No UX design: the home page is a plain, server-rendered list that works on a phone (epic Decision, 2026-12-22).
- Decision: 2026-12-23 — the author split the old story 6: the stand-in, dev stack and exclusion checks went to story 11 and the audit writer to story 12, both built before this story.
- Refined 2026-12-23: the Verify line no longer expects an audit line for a forged header from another container: that request never reaches Shelf (stand-in ADR, Negative tests).
- From story 5: no page was added there, so the page-check hardening on story 5's Notes (review-ci-gates-security-2026-12-24.md, rows 17-23) is this story's: quote-aware web/web_test.go scanner, extra tag and URL bans, htmx-config first on every page, representative data for each page, and a route-audit check that every text/html response goes through web.RenderPage.
- From story 5's review: the app listener's 404 and 405 answers (http.NotFound and ServeMux's 405 in internal/authz, and web.StaticHandler) carry no request ID yet; E01-REQ-22's generic error page must cover them. The files listener keeps one fixed body.
