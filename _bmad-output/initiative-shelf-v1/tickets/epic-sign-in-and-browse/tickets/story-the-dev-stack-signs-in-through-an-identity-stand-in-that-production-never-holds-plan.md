---
title: 'The dev stack signs in through an identity stand-in that production never holds'
type: feature
ticket: '11'
created: '2026-12-25'
status: built
baseline_revision: '0dc4482970d55170a6c4706e7f94f1674eeb2801'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-the-dev-stack-signs-in-through-an-identity-stand-in-that-production-never-holds.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-40, E01-REQ-49, E01-REQ-50; INV-02, INV-10, INV-11, INV-15; threats S1, S5

**Problem:** Sign-in needs Tailscale Serve's identity headers, so without a tailnet nobody can develop or test it. Anything that sets those headers can claim any identity, so it must never reach a release.

**Approach:** Add a standard-library HTTPS proxy in its own module, run by docker-compose in the release-built Shelf's network namespace. Add a CI script that proves the release build cannot link, hold or enable it.

## Boundaries & Constraints

**Always:** INV-02 (no exec; binary checks are shell), INV-10 (the stand-in reaches Shelf from `127.0.0.1`; proxy rules unchanged), INV-11 (stand-in keys refused at start), INV-15 (stand-in imports only the standard library). The ticket's requirements and verification table, and the ADR's "What the stand-in does" and X-checks, bind in full.

**Never:** stand-in code, flag, route, environment variable or config key in Shelf's module; a committed `go.work`; a change to config rules, `.golangci.yml`, `pins.txt` or the release build command. Sign-in and header stripping in Shelf (1.6); production Dockerfile, X-8, X-9 (1.7); audit (1.12).

**Decisions (author, 2026-12-25):**
- The Docker checks run as a required CI job, and the stack is checked locally before the pull request opens. One script does both: with Docker it runs the compose stack; `--local` runs the release-built Shelf and the stand-in as two processes sharing one network namespace.
- The first real Docker run is CI on a draft pull request. It is marked ready and merged only once every check is green. Giving the build container Docker access is put off until it costs more (likely story 1.7).

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-49 (S1) | Forged identity | Each ADR-listed header, mixed case and `_` spellings, also named in `Connection` | Backend sees only `STANDIN_LOGIN` and `STANDIN_NAME` (Q-encoded), from a `127.0.0.1` peer | — |
| E01-REQ-49 (S1) | Forged forwarding | `Forwarded`, `X-Forwarded-*` and `_` spellings, `X-Forwarded-Port` included | Only the stand-in's For, Host and Proto | — |
| E01-REQ-49 | Host | `localhost`, `localhost:9443` | Unchanged at the backend | — |
| E01-REQ-49, INV-11 | Bad settings | Empty login; backend `10.0.0.5:8080` or `localhost:8080`; bind `127.0.0.1`, `::1`, `0.0.0.0`, `::`, not an IP; unset with zero or two addresses | Exits non-zero before listening | Names the setting |
| E01-REQ-49 | Start | Valid settings | Prints the marker; HTTPS on both ports; new in-memory certificate each start | — |
| E01-REQ-49, INV-15 | Module gates | Stand-in imports `os/exec`; imports an unlisted module; its `go.mod` gains a `require` | CI fails each | Fixture names file and rule |
| E01-REQ-50 (S5) | Clean tree | Release binary | X-0, X-1, X-2, X-4, X-5, X-6 `ok`; exit 0 | — |
| E01-REQ-50 (S5) | X-10 wrong builds (a)–(d) | As in the ADR | Script fails on each | Names the stand-in, `go.work`, tag or flag |
| E01-REQ-50 | A check cannot run | Missing binary; `go list` error in (b) | `FAIL` for that check; later checks still run | Exit non-zero |
| E01-REQ-40 (S5) | Stand-in keys (X-6, X-7) | `dev_identity = true`; `[standin]` with `login`; `standin_login` | Refused, key named, no listener opened | Exit 1 |
| E01-REQ-40 | Dev stack | `docker compose up --build` | `https://localhost/healthz` 200 through the stand-in; files port 404; marker in the log | — |
| E01-REQ-40 (S1) | Other container | Forged header to Shelf's app listener port | Connection refused; public ports answer, by design | — |

</frozen-after-approval>

## Code Map

- `deploy/ci/build-release.sh` -- the one release build; call it, do not change it. Works with no `.git` (no vcs info).
- `deploy/ci/check-release-build.sh` -- `check()` covers settings, `-s -w` and a rebuild-and-compare. The rebuild differs for a binary built without `.git`, so X-2 needs a mode without it.
- `deploy/ci/check-lint-gates.sh` -- `nested_modules` must list `deploy/dev/standin`, whose files the tree check then skips. `tree_check DIR MODE` and the fixture runner are reusable for that module. `deploy/` becomes a top-level directory in its base copy.
- `.golangci.yml` -- probed: run in a nested module with `-c`, it catches `os/exec` there. Its allow list also holds Shelf and go-toml, so an exact stand-in `go.mod` (no `require`, no `go.sum`) closes that.
- `.github/workflows/ci.yml` -- jobs `test`, `lint`, `vuln`, `release`; `gates` compares a fixed result list, so a new job must join `needs` and `WANT`.
- `internal/config/config_test.go` -- `good`, `with()`, `TestDocumentedSample` (reads a repo file) are the patterns. Unknown keys already refuse: probed, each stand-in key is named, exit 1.
- `cmd/shelf` -- one flag, `-config`; `-h` exits 0. Logs `shelf ready` once both ports listen, `cannot listen` if a port is taken. Folders must exist.
- Config refuses a group-writable file, and a checkout under umask 002 is 0664, so the dev image copies it with a fixed mode.
- `golang:1.27.5-bookworm` exists: `sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e`.

## Tasks & Acceptance

**Execution:**
- [x] `deploy/dev/standin/{go.mod,main.go,main_test.go,Dockerfile}` -- the proxy as `package main`, its tests, its image -- E01-REQ-49.
- [x] `deploy/dev/{compose.yaml,shelf.Dockerfile,shelf.toml,sample/}`, `.dockerignore` -- the stack: Shelf from `build-release.sh`, non-root, two sample folders and two groups with different access; host ports on `127.0.0.1`, declared on `shelf` -- E01-REQ-40.
- [x] `internal/config/config_test.go` -- `TestConfigRefusesStandInKeys`; the dev config loads with the ticket's values -- X-7.
- [x] `deploy/ci/check-release-build.sh` -- a settings-only mode; default behaviour unchanged -- X-2.
- [x] `deploy/ci/check-release-exclusion.sh` -- X-0, X-1, X-2, X-4, X-5, X-6 on a given binary; `--self-test` for X-10 and the cannot-run case.
- [x] `deploy/ci/check-dev-stack.sh` -- the dev stack rows above. Default: compose, a second container that dials Shelf, the exclusion script on the binary copied out, then tear down. `--local`: the same requests against two processes, dialling the machine's own non-loopback address -- E01-REQ-40, S1.
- [x] `deploy/ci/check-lint-gates.sh`, `lint-fixtures/standin-*.go.txt` -- allowlist the module, run the tree check on it, require its exact `go.mod`, prove each gate fails.
- [x] `.github/workflows/ci.yml` -- vet, test, lint and govulncheck in the stand-in module; exclusion script and self-test in `release`; a `dev-stack` job, added to `gates`.
- [x] `docs/dev-stack.md`, `docs/ci-gates.md`, `docs/release-build.md`, stand-in ADR -- how to run it, switch login and change port; the new gates; a dated amendment to X-2.

**Acceptance Criteria:**
- E01-REQ-50: WHEN CI runs, the exclusion script shall check the binary `build-release.sh` built, and the binary the dev stack runs shall pass the same script.
- INV-15: WHEN the change is pushed, every existing gate shall still pass and no existing check or fixture shall be weakened.

## Implementation Notes

- 2026-12-25: every command in Verification passes, run on a committed copy of the tree, with `check-dev-stack.sh --local` as the only run of the stack. The Dockerfiles, `compose.yaml` and the script's Docker mode have not run; `docker-compose config` (v5.8.1) accepts `compose.yaml`. They first run in the `dev-stack` CI job.
- `--local` uses 18443 as the app's public port, because 443 may need root. The files port stays 8443, so the port number that Shelf and the stand-in share is still tested.
- The exclusion self-test also runs a small program that accepts every stand-in key, to show that X-5 and X-6 can fail. None of X-10's four builds makes them fail.
- 2026-12-25: the first Docker run, in CI on the draft pull request (#16), found one bug: `COPY --chmod=0644 shelf.toml /config/shelf.toml` also gave the new `/config` directory 0644, so Shelf's user could not enter it. The mode is now set in the build stage, and the `dev-stack` job passes.
- `check-dev-stack.sh` reports each failure as a GitHub annotation too, because the build session can read annotations but not job logs.
- Security check (ticket note): the `release` job runs the exclusion script on the same `bin/shelf` that `build-release.sh` made in that job, and the `dev-stack` job runs it on the binary copied out of the stack.

## Plan Change Log

## Review Triage Log

Pass 1 (quick lens), 2026-12-25. Verdicts: high 0, medium 2, low 4, false 1, maybe-false 0.

| # | Finding | Verdict | Route | Evidence / action |
|---|---|---|---|---|
| 1 | The ADR amendment and the exclusion script's header say `--settings` catches any setting a release does not have; it misses `-X` and other extra `-ldflags` | medium | patch | True: Go hides `-ldflags` under `-trimpath`, and only the rebuild catches them. The `release` job runs the full check on the same `bin/shelf`, so the release gate holds. Wording narrowed |
| 2 | `docs/dev-stack.md` lists settings that do nothing when exported, `STANDIN_BIND` included | medium | patch | `compose.yaml` passes only the login and name from the shell. The page now says where to set the rest |
| 3 | The page gives one symptom for every port mismatch | low | patch | A stand-in on another port than the published one gives no connection at all. Text corrected |
| 4 | `.dockerignore` matches `.env` and `*.local.toml` only at the root | low | patch | Patterns there are anchored, unlike `.gitignore`. Now `**/` |
| 5 | `copy_tree` can fail on a tree with a deleted file | low | patch | The loop's last test sets the pipeline status under `pipefail` |
| 6 | Self-test (b) hard-codes the Go version | low | patch | Now read from `go.mod` |
| 7 | Do not commit the `.fuse_hidden` file | false | reject | Not in the diff; it is left out when staging |

## Design Notes

- **The stand-in is `package main`**, which Go refuses to import. X-10's builds (a) and (b) need an importable one, so the self-test rewrites the package name in its temporary copy.
- **One lint config for both modules.** A second would need its own hash pin and fixtures.
- **X-6 needs a control.** The script first starts Shelf on the sample config without the extra key and leaves it holding both ports. A refused run that tried to listen would then log `cannot listen`. The control also proves the sample is otherwise valid.
- **`X-Forwarded-*` is deleted by prefix.** `ReverseProxy` alone removes only For, Host and Proto.
- **Backends are `host:port` settings**, `STANDIN_APP_BACKEND` (`127.0.0.1:8080`) and `STANDIN_FILES_BACKEND` (`127.0.0.1:8443`), so a wrong host can be refused.
- **Config and samples are copied into the dev image** through a second build context, because `.dockerignore` hides `deploy/dev/` from the first. Editing them needs `up --build`.

- **What `--local` cannot show:** the build container has no Docker and blocks user namespaces, so the Dockerfiles and compose wiring first run in CI, on the draft pull request.

## Verification

**Commands:**
- `CGO_ENABLED=0 go vet ./... && go test ./...`, in the root and in `deploy/dev/standin` -- pass
- `~/go/bin/golangci-lint run -c <repo>/.golangci.yml ./...` and `~/go/bin/govulncheck ./...`, in both modules -- clean
- `PATH=$PATH:~/go/bin deploy/ci/check-lint-gates.sh` -- every line `ok`
- On a clean committed tree: `deploy/ci/build-release.sh bin/shelf`, then `check-release-build.sh` and `check-release-exclusion.sh`, each on `bin/shelf` and with `--self-test` -- pass
- `deploy/ci/check-dev-stack.sh --local` -- every line `ok`, before the pull request
- `shellcheck` on changed scripts -- nothing new

**Manual checks:**
- Security review: the exclusion script runs on the release build, not only a test build.
