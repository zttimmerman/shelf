---
id: 11
type: story
title: "The dev stack signs in through an identity stand-in that production never holds"
parent: epic-sign-in-and-browse
covers: [E01-REQ-40, E01-REQ-49, E01-REQ-50]
okrs: []
invariants: [INV-02, INV-10, INV-11, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [2, 5]
refined: true
hitl: false
risk: high
---

# The dev stack signs in through an identity stand-in that production never holds

## Description

A docker-compose dev stack runs the release-built Shelf behind a standard-library stand-in for Tailscale Serve, which sets identity headers only from its own settings. A CI script proves that no release build can link, hold or enable that stand-in.

## Requirements

- **E01-REQ-40 — Dev stack:** WHEN a developer runs the docker-compose stack, the stack shall start Shelf with the identity stand-in and sample folders.
- **E01-REQ-40 — Dev config:** The dev config shall pass story 5's validation with `host = "localhost"`, `files_port = 8443` and `trusted_proxies = ["127.0.0.1"]`.
- **E01-REQ-40 — Dev Shelf build:** The dev stack shall run `cmd/shelf` built by story 10's release build command from a dev-only build file in `deploy/dev/`.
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
- **E01-REQ-50 — Release binary:** The script shall run its binary checks on the binary built by story 10's release build command, never a test build.
- **E01-REQ-50 — No workspace:** IF a `go.work` file exists anywhere in the checkout, THEN check X-0 shall fail.
- **E01-REQ-50 — No silent skip:** IF a check cannot run, THEN the script shall print `FAIL` for that check.
- **E01-REQ-50 — Run every check:** WHEN a check fails, the script shall run the remaining checks and then exit non-zero.
- **E01-REQ-50 — Self-test:** IF the script passes any of X-10's four deliberately wrong builds, THEN CI shall fail.

## Invariants & Boundaries

- Binding invariants: `INV-02` (no exec: the checks are a shell script, not a Go test), `INV-10` (the stand-in reaches Shelf from `127.0.0.1`, unchanged rules), `INV-11` (stand-in keys refused at start), `INV-15` (stand-in module allows only the standard library)
- Threat rows and their negative tests here: S1 (stand-in strips forged headers; Shelf's app listener refuses other containers), S5 (stand-in excluded from release builds and refused by config).
- Must not add: any stand-in code, flag, route, environment variable or config key in Shelf's module; any committed `go.work`.
- Must not change: story 5's config rules; the dev config is a normal production config.
- Production image checks X-8 and X-9 and the production Dockerfile are story 7's.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-49 (S1) | Client sends each listed identity header in mixed case and `_` spellings, plus forged `Forwarded` and `X-Forwarded-*` | Backend sees only `STANDIN_LOGIN`, the stand-in's forwarded values and a `127.0.0.1` peer | Stand-in module test |
| E01-REQ-49 | Empty `STANDIN_LOGIN`; backend `10.0.0.5`; `STANDIN_BIND` `127.0.0.1`, `0.0.0.0`, `::`; unset with two addresses | Stand-in refuses to start each time | Stand-in module test |
| E01-REQ-49 | Stand-in module fixture importing `os/exec` or a non-standard package | CI fails | CI lint fixture |
| E01-REQ-50 (S5) | Release build of a clean tree | X-0, X-1, X-2, X-4, X-5, X-6 print `ok`; script exits 0 | CI |
| E01-REQ-50 (S5) | X-10 wrong builds: `require` and `replace` with an import; `go.work` with an import; `-tags devstandin`; no `-trimpath` and no `-s -w` | Script fails on each, naming the stand-in, the `go.work`, the tag or the missing flag | CI self-test |
| E01-REQ-50 | A check forced to error, then a later check that fails | `FAIL` for both; every check ran; non-zero exit | CI self-test |
| E01-REQ-40 | `docker compose up` | Shelf reachable at `https://localhost` with the stand-in login; stand-in prints the marker | Manual run |
| E01-REQ-40 (S1) | Another container on the compose network dials Shelf's app listener port with a forged identity header | Connection refused; no audit line, because the request never reaches Shelf | Manual run |
| E01-REQ-40 (S5) | `TestConfigRefusesStandInKeys` (X-7) and X-6 on the release binary: `dev_identity = true`; `[standin]` with `login`; `standin_login` | Refuses each, naming the key; no listener opens | Unit test and CI |

Verify: run `docker compose up`, see the stand-in print its marker and reach Shelf's `/healthz` at `https://localhost`; from another container on the compose network, dial Shelf's app listener port and see connection refused; see the exclusion script pass on the clean release build and fail on each X-10 wrong build.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2), section Structural seed and operations
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, sections Decision, Trust path, How production excludes it, Negative tests and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md (unknown keys refuse the stand-in keys)
- security — docs/security-invariants.md, INV-02, INV-10, INV-11, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Spoofing (S1, S5)

## Notes

- High risk: one check beyond the criteria — a security review checks that the exclusion script runs on the release build, not only a test build (stand-in ADR, Confirmation).
- Decision: 2026-12-23 — split from the old story 6 at the author's request; built before stories 12 and 6.
- Until story 6, the stand-in's identity headers reach a Shelf with no sign-in; the manual sign-in checks are story 6's Verify.
- From story 10: go version -m never shows -ldflags when -trimpath is set (go.dev/issue/52372), so X-2 cannot check -s -w there; reuse deploy/ci/check-release-build.sh (no symbol table, no DWARF) and amend the stand-in ADR's X-2 to match.
