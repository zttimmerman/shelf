---
title: 'ADR for the development identity stand-in'
type: chore
ticket: '2'
created: '2026-12-23'
status: built
baseline_revision: '60789812f4c8e6cd8b1f3fb6a1e6bbfc7af389d3'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
followup_review_recommended: true
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
warnings: [oversized]
deferred: []
---

<intent-contract>

## Intent

**Traces:** E01-REQ-03, INV-10, INV-11, INV-15

**Problem:** Story 6 (1.6) builds the docker-compose dev stack, which must supply Tailscale-style identity headers without Tailscale. No decision says how, or how a production build is proved to hold no such path. A stand-in that ships would be a built-in way to claim any identity (threats S1, S5).

**Approach:** Write one decision record in the format of the accepted ADRs. It names the mechanism, the INV-10 trust path, how production excludes the stand-in, the fail-closed rule, and the negative tests 1.6 builds. Back the header facts with Tailscale's source at the pinned version, and back the exclusion method with a scratchpad probe.

## Boundaries & Constraints

**Always:** INV-10: Shelf honours identity and `X-Forwarded-*` headers only from a peer in `trusted_proxies`; story 5 (1.5) refuses a non-loopback entry, and the ADR must not loosen that. INV-11: a production build refuses any config that enables the stand-in. INV-15: if the stand-in needs a dependency, the ADR carries its case. INV-02: no `os/exec` anywhere in Shelf's module, tests included. The production sign-in path in AD-2 does not change. The ADR lives under `_bmad-output/initiative-shelf-v1/`. Status stays Proposed (frontmatter `status: draft`); never write "accepted".

**Never:** no Go code, compose file, Dockerfile or CI script in the repo; 1.5 and 1.6 build those. No change to `docs/security-invariants.md`, the spine, the threat model or any ticket file. No Landlock (1.3) or audit rotation (1.4) decisions. No "dev mode" or plain-HTTP mode inside Shelf. Probes live in the scratchpad and are never committed.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-03 | Mechanism | ADR | Names one mechanism (separate proxy or Shelf code), compares the alternatives, and gives a recommendation | Where the evidence does not settle it, the ADR says so and lists it as a question for the author |
| INV-10 | Trust path | Dev stack request | Shelf sees the stand-in's connection from a loopback address that is in `trusted_proxies`; the same Shelf code and config rules as production | A design that needs a non-loopback `trusted_proxies` entry is rejected |
| INV-10 | Forged headers to the stand-in | Client sends `Tailscale-User-Login` and `Tailscale_User_Login` | The stand-in removes every variant, as Serve does, then sets its own | Shown by probe output in the ADR |
| INV-11 | Config enables the stand-in | Production binary, config with a stand-in key | Refuses to start, names the key | Named test, built in 1.6 |
| E01-REQ-03 | Production binary and image | Release build | No stand-in package, symbol, marker, route, flag or file | Named tests, run on the release build, built in 1.6 |
| INV-15 | Dependencies | Stand-in program | Standard library only; no INV-15 case needed, stated with evidence | A needed dependency gets its INV-15 case in the ADR |

</intent-contract>

## Code Map

- `_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md` -- format to copy: frontmatter (`template: decision-record`, `version`, `status`, `created`, `updated`, `sources`), then Status, Context, Decision drivers, Options considered, Decision, Evidence, Consequences, Confirmation, Links. Status line reads "Proposed. …" until accepted.
- `_bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md` -- second example of the format.
- Spine (no change): AD-2 (tailscaled in the same container, Serve to localhost listeners, files listener ignores identity headers), `identity` module, Deployment line and deferred-decisions row for the stand-in, `deploy/` holds the compose file.
- Story 5 ticket `story-shelf-starts-only-from-a-safe-config.md` lines 34-36: no auth mode, empty `trusted_proxies`, non-loopback entry all refuse start; unknown keys refuse start (TOML ADR).
- Story 6 ticket `story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md`: E01-REQ-40 rows (dev stack, production build test, stand-in config refused); verify step switches to an unlisted login and to a header sent from another container.
- Story 7 ticket: E01-REQ-36 compose CI test (forged header from another container gets connection refused).
- Tailscale v1.106.6 `ipn/ipnlocal/serve.go` (fetched to scratchpad `ts/serve.go`): `addTailscaleIdentityHeaders` lines 1169-1200 deletes `Tailscale-User-Login`, `-User-Name`, `-User-Profile-Pic`, `-Funnel-Request`, `-Headers-Info` with underscore variants (`delHeaderVariants`), sets no identity for tagged nodes or local traffic, Q-encodes non-ASCII values; `addProxyForwardedHeaders` lines 1159-1167 sets `X-Forwarded-Host`, `-Proto`, `-For`; `expandProxyArg` line 1511 targets `http://127.0.0.1:<port>`.

## Tasks & Acceptance

**Execution:**
- [x] scratchpad `standin/` -- write a standard-library stand-in proxy prototype and a header-echo backend; run it with forged headers (including underscore variants) and capture verbatim output -- the ADR's mechanism evidence.
- [x] scratchpad `exclusion/` -- a toy root module with `cmd/shelf` and a nested stand-in module; run the exclusion checks the ADR names (`go list -deps`, `go version -m`, `go tool nm`, marker grep) on a binary built with release-style flags, and show one check failing when the stand-in is wrongly linked -- the exclusion evidence.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md` -- write the ADR, status Proposed.

**Acceptance Criteria:**
- E01-REQ-03: The ADR shall name the mechanism as a separate proxy or as Shelf code.
- E01-REQ-03: The ADR shall state that Shelf accepts stand-in headers only from a configured trusted proxy address (INV-10).
- E01-REQ-03: The ADR shall state how production builds and the production image exclude the stand-in.
- E01-REQ-03: The ADR shall state that a production build refuses any config that enables the stand-in (INV-11).
- E01-REQ-03: The ADR shall name each negative test, what it runs on, and that it runs on the release build, not only a test build.
- E01-REQ-03: IF the stand-in needs a dependency, THEN the ADR shall carry its INV-15 case; otherwise it shall state that none is needed.
- WHEN the author accepts the ADR, the ADR shall show status accepted with the date.

## Implementation Notes

- Serve also deletes `Tailscale-App-Capabilities` with its variants (`addAppCapabilitiesHeader`, serve.go line 1238), so the stand-in deletes six headers, not five. The ADR cites the line.
- `serve.go` re-fetched from the v1.106.6 tag matched the scratchpad copy (SHA-256 `75d3d818…870a`); tag commit `bd219a18…2d22d`.
- Extra probe `bindprobe/`: Shelf on `127.0.0.1:8443` and the stand-in on `0.0.0.0:8443` collide; the container's own address does not. So the stand-in binds that address, and browser-facing ports match production.
- Exclusion probe findings in the ADR: `go tool nm` is blind on a stripped (`-s -w`) binary and misses inlined code, so X-3 treats an empty table as a failure and the script runs every check; the build tag option (B) is caught only by `-tags` in the build info and the marker. (Superseded 2026-12-23: release binaries are stripped and X-3 is left out of the script.)
- No container runtime here: compose wiring and image checks X-8 and X-9 are unprobed; the ADR says so.
- Open questions left for the author at first build: mechanism choice; rootless Docker and host port 443 versus the config's origin; stripped release binaries and X-3. All three answered 2026-12-23 (next line).
- 2026-12-23, author's answers: option A chosen; optional `app_port` (default 443) in story 1.5's config so the dev stack can use another port, with the 1.5 tests named in the ADR; release binaries stripped and X-3 left out, on the ADR's recommendation. Status stays Proposed.

## Plan Change Log

## Review Triage Log

### 2026-12-23 — Review pass
- verdicts: 8 findings — high 0, medium 5, low 3, false 0, maybe-false 0
- findings:
  - `[medium]` `[patch]` Trust path claims other containers are refused on Shelf's ports "as in production"; on 8443 they reach the stand-in — Bullet, diagram and Consequences now say only the app port refuses; 443 and 8443 answer through the stand-in by design.
  - `[medium]` `[patch]` "Cannot link without a go.mod change" ignores `go.work` — Release build and X-1 run with `GOWORK=off`; new X-0 fails on any `go.work`; X-10 gains a workspace wrong build; probe E shows the workspace build caught.
  - `[medium]` `[patch]` X-3 (`go tool nm`) never shown catching a linked stand-in — Probe F (`//go:noinline`) shows X-3 failing; X-3 labelled supplementary, X-1/X-2/X-4 carry the requirement; open question 3 adjusted.
  - `[low]` `[patch]` Summary after the wrong builds contradicts the output for C and D — Reworded to match the output.
  - `[medium]` `[patch]` No route check named on the release build — Stated as a known limit, with why the test-build route audit covers the release build.
  - `[medium]` `[patch]` Unclear whether the 1.6 script skips X-8/X-9 before an image exists (fail-open) — Story 1.7 adds them with its Dockerfile; "No silent skips" rule added.
  - `[low]` `[patch]` Compose host ports' service unspecified; `network_mode: service:` services cannot declare `ports:` — Bindings sit on `shelf`; stand-in recreated with it.
  - `[low]` `[patch]` Prototype error line looked truncated — The source message was short, not cut; reworded in the probe, re-run, output replaced.

### 2026-12-23 — Review pass (after the author's answers; diff against main)
- verdicts: 11 findings — high 0, medium 7, low 4, false 0, maybe-false 0
- findings:
  - `[medium]` `[patch]` "app port" means both the public `app_port` and story 1.5's listener port; diagram and Consequences used the listener sense — Defined `app_port` as the public origin port only, asked 1.5 for a distinct listener key name, renamed listener mentions to "app listener", and explained the two same-port rules.
  - `[medium]` `[patch]` Story 1.6's Verify line expects an audit line for the other-container case, which is refused before reaching Shelf — ADR says so and lists the wording change under Follow-up for other tickets.
  - `[medium]` `[patch]` How the stand-in finds its bind address is unspecified — Added `STANDIN_BIND`, the default (the one non-loopback IPv4 address), and refusal on loopback, unspecified, none or several.
  - `[medium]` `[patch]` The dev stack's Shelf image in 1.6 is undefined — Added the 1.6 dev-only build with the release command, the root `.dockerignore`, the 1.7 handover, and X-2/X-4 on that binary.
  - `[medium]` `[patch]` Route-limit reasoning ignores cgo build constraints — CI runs the route-audit test with the release environment (`CGO_ENABLED=0`, same GOOS/GOARCH).
  - `[medium]` `[patch]` X-10 does not exercise the `-tags` and release-flag checks, X-5 or X-6 — X-10 now makes four wrong builds and runs X-5/X-6 on (a); states which binary (b) is.
  - `[low]` `[patch]` Probe E stopped at the first error, against "runs every check" — ADR says the real script runs every check after a failure, and notes the probe's difference.
  - `[medium]` `[patch]` Serve's `r.Out.Host = r.In.Host` missing from the stand-in steps — Added as step 5, with lines 1014-1019.
  - `[low]` `[patch]` Plan Design Notes stale (five headers; open question) — Updated.
  - `[low]` `[patch]` Plan Implementation Notes and Auto Run Result stale on open questions and X-3 — Marked superseded and rewrote the result.
  - `[low]` `[patch]` Requirements set for 1.5, 1.6, 1.7 that their tickets lack, and the CSP record's app-origin wording — Added "Follow-up for other tickets" to the ADR; tickets and the accepted CSP record are left unedited for the author.

## Design Notes

Mechanism, chosen by the author on 2026-12-23 (first proposed here as the recommendation):

- **Separate proxy, sharing Shelf's network namespace.** A small standard-library Go program (`httputil.ReverseProxy` with `Rewrite`) in its own nested Go module under `deploy/dev/`, run by compose with `network_mode: "service:shelf"`. It connects to Shelf on `127.0.0.1`, exactly as tailscaled does in production, so the dev config uses `trusted_proxies = ["127.0.0.1"]` and Shelf's code and validation are identical in both. It mirrors Serve: delete the six headers (the five identity headers plus `Tailscale-App-Capabilities`) and their underscore variants, set `X-Forwarded-*`, set the login from its own startup setting (never from the client), Q-encode non-ASCII. It serves HTTPS with a self-signed certificate made at start, so Shelf's `https` origins, `Secure` and `__Host-` cookies work unchanged and Shelf gains no HTTP mode. It fronts both the app and files ports. Host ports are published on `127.0.0.1` only.
- **Why not Shelf code behind a build tag:** it puts an identity-injection path into the `identity` package and makes exclusion depend on one `-tags` flag; it changes AD-2's sign-in path. **Why not a separate container on the compose network:** its address is not loopback, so 1.5 refuses it, and loosening that would weaken S1. **Why not Caddy or nginx:** a third-party image for a dozen lines of logic, and less exact mirroring of `delHeaderVariants`. **Why not real tailscaled:** needs a tailnet; the story says without Tailscale.
- **Fail closed:** Shelf has no stand-in key at all, so any such key is an unknown key and refuses start (TOML ADR). 1.6 adds a test with named examples (`dev_identity`, `[standin]`) so this cannot regress silently.
- **INV-02 trap:** building and running the release binary needs `os/exec`, which Shelf's module forbids even in tests. So the release-build checks are a CI script, not Go tests.

## Verification

**Commands:**
- `go run .` in scratchpad `standin/` -- expected: forged identity headers and underscore variants are gone; the stand-in's login is set
- scratchpad `exclusion/` check script -- expected: passes on the clean build, fails naming the stand-in when it is linked
- `git status --short` -- expected: only the ADR and this plan

**Manual checks (if no CLI):**
- The author reads the ADR and accepts it, or asks for changes.

## Auto Run Result

Status: built

- **Summary:** one decision record, Proposed (frontmatter `status: draft`), for the development identity stand-in. The author chose (2026-12-23) a standard-library proxy in its own nested module at `deploy/dev/standin/`, sharing Shelf's network namespace, so Shelf sees it from `127.0.0.1` with `trusted_proxies = ["127.0.0.1"]` as in production. Shelf has no stand-in code or key, so any stand-in key is an unknown key and refuses start. Release-build checks X-0 to X-10 (X-3 left out, since release binaries are stripped) live in a CI script, because INV-02 bans `os/exec` in Go tests. An optional `app_port` (default 443) lets the dev stack use another public port. No dependency.
- **Files changed:** `_bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md` (new ADR); this plan.
- **Review:** two quick passes. Pass 1: 8 findings, all patched (medium 5, low 3). Pass 2, after the author's answers, against main: 11 findings, all patched (medium 7, low 4). None deferred or rejected.
- **Follow-up review recommended: true.** Pass 2 patched seven medium entries (patched counts: high 0, medium 7, low 4). The unverified risk: the new bind-address rule, the dev-only Shelf build and the four-build X-10 have been reviewed only as written, and none of the compose wiring has run.
- **Verification:** Tailscale v1.106.6 `serve.go` read at the cited lines; scratchpad probes (stand-in prototype, shared-port bind in a container, exclusion checks on clean, stripped and wrong builds A-F) ran and their output is in the ADR verbatim; `git status --short` showed only the ADR and this plan before each commit.
- **Residual risks:** no Docker runtime was available, so the compose wiring, `STANDIN_BIND` detection, image checks X-8/X-9 and the browser flow with the self-signed certificate and `__Host-` cookies are unrun. The author has not accepted the ADR. Stories 1.5, 1.6 and 1.7 need ticket refinement for the work listed under the ADR's "Follow-up for other tickets", and the accepted CSP record needs a short amendment for `app_port`.
