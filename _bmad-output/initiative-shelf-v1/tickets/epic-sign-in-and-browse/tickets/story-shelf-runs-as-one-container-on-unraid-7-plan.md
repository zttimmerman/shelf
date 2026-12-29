---
title: 'Shelf runs as one container on Unraid 7'
type: feature
ticket: '7'
created: '2026-12-25'
status: built
baseline_revision: '5b058fd0847fc3d8e94fe31c99d92c3d85a0454c'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-runs-as-one-container-on-unraid-7.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-33, E01-REQ-34, E01-REQ-35, E01-REQ-36, E01-REQ-37, E01-REQ-38, E01-REQ-39, E01-REQ-41, E01-REQ-54, E01-REQ-55, E01-REQ-56, E01-REQ-57; OKR-1, OKR-2; INV-02, INV-10, INV-11

**Problem:** Shelf runs only as a bare binary or in the dev stack. There is no image holding `tailscaled`, no Unraid template, no install notes, and nothing that checks a production image.

**Approach:** Build one image with `tailscaled`, Shelf and a small init script, plus an Unraid template, a sample config and install notes. CI builds the image and tests everything that needs no tailnet. The author runs the on-server checks.

**Decisions (author, 2026-12-25):**
- **Tailnet side door (S1):** Shelf's two listeners move from `127.0.0.1` to `127.0.0.2`. In userspace mode `tailscaled` forwards any port Serve does not handle to `127.0.0.1`, the one address Shelf trusts, so a tailnet peer could forge a login. `trusted_proxies` stays `127.0.0.1`.
- **Image size:** the limit is 150 MB unpacked. This replaces the 60 MB in E01-REQ-37, which did not count Tailscale.
- **Automatic Tailscale setup:** the container starts Tailscale, asks for sign-in and sets up both Serve ports itself. Opening the sign-in link from the container's log is the only Tailscale step inside the container.

## Boundaries & Constraints

**Always:**
- INV-02: Shelf neither starts nor controls `tailscaled`; the init script does.
- INV-10: only Tailscale Serve reaches Shelf with an identity Shelf trusts. The sample config trusts `127.0.0.1` only.
- INV-11: if either process ends, for any reason, the container ends.
- Nothing in the container runs as root or needs a capability.
- The Shelf binary comes only from `deploy/ci/build-release.sh`. Every download and base image is pinned by SHA-256.
- `/config` holds `shelf.toml` (not Shelf's, 0644), `state/` (Shelf) and `tailscale/` (`tailscaled`), and nothing else.

**Never:**
- No dropping `tailscaled` from the image or giving the two processes different uids; both wait for the author's Unraid finding (E01-REQ-57).
- No Tailscale auth key in the image, template or config. No Funnel, and no `tailscale serve reset`.
- No published ports, host networking, registry push, signed release or setup guide (E05).
- No Landlock (1.8), listing (1.8) or search (1.9). No new config key, flag or Go dependency.
- No weakening of an exclusion check. No stand-in in the production image or its CI test.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-33 | Running container | Valid config | `tailscaled` (userspace) and Shelf, both non-root | — |
| E01-REQ-34 | One process dies | `kill -9` on either | The other is stopped; the container exits non-zero | — |
| E01-REQ-34, INV-11 | Refused config | Missing or unsafe `shelf.toml` | Container exits; the log names the problem | — |
| E01-REQ-34 | `docker stop` | SIGTERM to the init | Both stop cleanly, within Docker's 10 s | — |
| E01-REQ-35 | First start, signed out | Empty `/config/tailscale` | The log shows the sign-in link; after sign-in, 443 goes to `127.0.0.2:8080` and 8443 to `127.0.0.2:8443` | Shelf and `tailscaled` keep running while signed out |
| E01-REQ-35 | Later start | Saved Tailscale state | No sign-in; both Serve ports set again, with the same result | A failed setup command is logged and retried; it does not end the container |
| E01-REQ-36 (S1) | Tailnet side door | Connection to `127.0.0.1:8080` or `:8443` inside the container, forged identity header | Connection refused, no audit line | — |
| E01-REQ-36 (S1) | Side door | Another container, forged identity header, ports 8080 and 8443 | Connection refused, no audit line | — |
| E01-REQ-55 (E2) | Shelf's user attacks its config | Write, `chmod`, rename or replace `shelf.toml` | All refused | — |
| E01-REQ-55 | After a sign-in and a restart | `/config` | Exactly `shelf.toml`, `state`, `tailscale` | — |
| E01-REQ-54 (S5) | Fixture images | A file under `deploy/dev`; a `STANDIN_LOGIN` entry | X-8 fails; X-9 fails | A check that cannot run prints `FAIL` |

</frozen-after-approval>

## Code Map

- `deploy/dev/shelf.Dockerfile` -- to delete. Reuse its pinned Go image and its note on `COPY --chmod`.
- `deploy/dev/compose.yaml` -- builds the file above; needs the production Dockerfile, `entrypoint: ["/shelf"]`, and `shelf.toml` and `sample/` as read-only bind mounts, since the image holds neither.
- `deploy/ci/check-release-exclusion.sh` -- add X-8 and X-9; follow its `ok`/`fail` style and its rule that no check is skipped silently. X-4 lists the strings.
- `deploy/ci/check-dev-stack.sh` -- `with_docker` reads the Go image from the deleted file and copies out `/shelf`; its audit path is `/config/state/audit/`.
- `.github/workflows/ci.yml` -- `gates` has a job list and a matching `WANT` count.
- `cmd/shelf/run.go` `listen`, `deploy/dev/standin/main.go` `backend` -- the listener address, now `127.0.0.1`. `cmd/shelf/run_test.go` uses `127.0.0.2` as its untrusted source, so it needs another address. A connection to `127.0.0.2` still has source `127.0.0.1`.
- `cmd/shelf/main.go` `stateDir` -- already `/config/state`; Shelf never creates it.
- `tailscaled` 1.106.6, tried as uid 99: it starts signed out, stays up and writes only under `--statedir`, except its log config, which goes to the home directory unless `TS_LOGS_DIR` is set. Its CLI looks for `/var/run/tailscale/tailscaled.sock`. While signed out, `tailscale serve` fails at once ("Logged out."), and `tailscale up` prints the link and waits.
- Tailscale tarball: `https://pkgs.tailscale.com/stable/tailscale_1.106.6_amd64.tgz`, SHA-256 `c5913f5e0ffe507759df6bdc318c6668b808dd798dd48ccdb085403c3b702eb7` (matches the published sum). A copy is unpacked in `/data/shelf-scratch/1-7/ts/`; keep other large scratch files under `/data/shelf-scratch/1-7/`, since `/tmp` is small and shared.
- This machine has no Docker or busybox. The image's shell is busybox `ash`: check that `wait -n` works there, in CI, or avoid it.
- Unrelated: the untracked `.fuse_hidden*` file in the tickets folder. Leave it alone and never commit it.

## Tasks & Acceptance

**Execution:**
- [x] `cmd/shelf/run.go`, `cmd/shelf/run_test.go`, `deploy/dev/standin/` -- listen on and forward to `127.0.0.2`; test that `127.0.0.1` is refused on both ports.
- [x] `deploy/Dockerfile`, `deploy/init.sh` -- the image: Alpine by digest, Tailscale's tarball by SHA-256, Shelf, the init with its Tailscale setup; `USER 99:100`; `/config` root-owned with `state/` and `tailscale/` owned by 99:100. No BuildKit-only syntax, so Unraid's Docker can build it.
- [x] `deploy/unraid/shelf.xml`, `deploy/unraid/shelf.toml` -- template (bridge, drop all, `no-new-privileges`, `/config` rw, `/data/media` ro) and a matching view-only sample config.
- [x] `deploy/ci/check-release-exclusion.sh` -- X-8 and X-9 behind `--image`, and a self-test on fixture images.
- [x] `deploy/ci/check-image.sh`, `.github/workflows/ci.yml` -- a new `image` job, required by `gates`: size (150 MB), exclusion checks on the image and its copied-out binary, and every matrix row, with the sample config.
- [x] `deploy/ci/check-init.sh` -- runs the init against stub programs, without Docker: sign in, then both Serve commands; retry; kill either; SIGTERM. CI runs it too.
- [x] `deploy/dev/compose.yaml`, `deploy/ci/check-dev-stack.sh`, `deploy/dev/shelf.Dockerfile` -- move to the production Dockerfile; delete the old one.
- [x] `docs/install.md` -- build, prepare `/config`, add the template, open the sign-in link, the Serve commands as a fallback, tailnet prerequisites (HTTPS certificates; key expiry off for this device), keep Unraid's "Use Tailscale" off, a tailnet policy allowing only 443 and 8443, the on-server checks to record, updates, backups and logs (each E01-REQ-56 item), accepted risks.
- [x] `docs/config.md`, `docs/dev-stack.md`, `docs/ci-gates.md`, the spine (AD-2 listener address, image limit, mounts table, `state` row), the stand-in ADR and the threat model's S1 row -- match the change.

**Acceptance Criteria:**
- E01-REQ-35: The container shall set up Serve for 443 and 8443 after sign-in, the install notes shall give the same commands as a fallback, and Tailscale's state shall persist under `/config/tailscale`.
- E01-REQ-38: WHILE idle, the Shelf process shall use 100 MB or less, checked in CI and again on Unraid.
- E01-REQ-39: The template shall publish no port and mount `/data/media` read-only.
- E01-REQ-54: No dev-only Shelf build file shall remain.
- E01-REQ-41, E01-REQ-57 (OKR-2): The install notes shall tell the author what to time and record in the story's Notes.

## Implementation Notes

- The init polls its two children once a second instead of using `wait -n`: in Alpine 3.25's busybox `ash`, `wait -n` accepted the option but did not return when the first child ended.
- `tailscale serve` can exit 0 with nothing set, while the tailnet does not allow HTTPS. So the init checks `tailscale serve status --json` before it stops trying.
- The template sets `--hostname=shelf`. Without it, the device's name would be the container's ID, which changes each time the container is made again.
- Tried outside Docker with the real `tailscaled` 1.106.6, the init under Alpine's `ash`, the release-built Shelf and Tailscale's test control server: sign-in through the link, both Serve ports set, no sign-in on the second start, a forged login over Serve replaced by the real one, and a tailnet connection straight to port 8080 refused.
- `check-image.sh` measures the size from `docker export`, because `docker image inspect` gives a different number depending on Docker's image store.
- Not run here, because this machine has no Docker: the image build, `check-image.sh` and `check-dev-stack.sh` without `--local`. X-8, X-9 and their self-test ran against a stand-in for the `docker` command.

## Plan Change Log

- 2026-12-29, recorded late: pull request 20 (merged 2026-12-26) publishes the image to `ghcr.io`, because the author wanted Unraid to pull it. This replaces "No registry push" under Boundaries and "Installing before E05" in the Design Notes.

## Review Triage Log

| # | Finding | Verdict | Route | Evidence |
|---|---|---|---|---|
| 1 | `docs/install.md` step 8, "Tailnet side door", runs after step 7 limits the tailnet policy | medium | patch | Step 7 allows only 443 and 8443, so the policy drops 8080 before `tailscaled` forwards it. The check would pass with the S1 hole open, and "No connection" accepts a timeout |
| 2 | `docs/install.md` step 8, "Unlisted account", has the same ordering problem | medium | patch | Step 7's grant names one login, so Tailscale blocks the unlisted account before Shelf can refuse it |
| 3 | `docs/install.md` step 2 offers `docker image prune -a` before any container uses `shelf:local` | medium | patch | `-a` removes every image without a container, so it removes the one just built; step 4 then fails |
| 4 | The epic and the story still say 60 MB (E01-REQ-37) | low | defer | True, but this workflow never edits tickets. The author's decision is in this plan, and the spine has the new limit |

## Design Notes

- **Init:** a shell script as PID 1. It starts both, passes SIGTERM on, waits for the first to end, stops the other and exits. No supervisor and no restart: Docker owns restarts.
- **Tailscale setup** runs beside the two processes and is not one of them: its end or failure never stops the container. It waits for `tailscaled`, runs `tailscale up` only when not signed in, then `tailscale serve --bg` for each port. Until Serve is set, nothing can reach Shelf, so failure is closed.
- **No auth key:** it would sit in plain text in Unraid's template, to save one click.
- **One uid, 99:100,** Unraid's `nobody:users`, so Shelf can read the shares. With all capabilities dropped the init cannot switch uid, so a bug in Shelf could read Tailscale's state. This is the story's open question, stated in the install notes.
- **`/config` itself is root-owned.** Otherwise Shelf's user could rename `shelf.toml` away and put its own there.
- **Installing before E05:** the author builds the image on the server from a checkout. No registry.
- **The dev stack skips `tailscaled`:** the stand-in plays Serve's part. The "kill either process" check runs on the production image in CI instead.
- **The CI image test uses `docker run` on a user network,** not a second compose file: same network, one file fewer.

## Verification

**Commands:**
- `go vet ./... && go test ./...`, `golangci-lint run -c .golangci.yml ./...` and `deploy/ci/check-lint-gates.sh` -- expected: pass
- `shellcheck deploy/init.sh deploy/ci/*.sh` -- expected: nothing new
- `deploy/ci/check-dev-stack.sh --local`, `deploy/ci/check-init.sh` -- expected: every check ok
- `deploy/ci/check-image.sh`, `deploy/ci/check-dev-stack.sh` -- expected: every check ok. Docker only, so these run in CI

**Manual checks (if no CLI):**
- The author, on Unraid: every "Author" row of the story's Verification table. If two Serve ports do not work, stop and take it to the architect before 1.8.
