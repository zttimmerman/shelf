---
id: 7
type: story
title: "Shelf runs as one container on Unraid 7"
parent: epic-sign-in-and-browse
covers: [E01-REQ-33, E01-REQ-34, E01-REQ-35, E01-REQ-36, E01-REQ-37, E01-REQ-38, E01-REQ-39, E01-REQ-41, E01-REQ-54, E01-REQ-55, E01-REQ-56, E01-REQ-57]
okrs: [OKR-1, OKR-2]
invariants: [INV-02, INV-10, INV-11]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
after: [6]
refined: true
hitl: true
risk: high
---

# Shelf runs as one container on Unraid 7

## Description

One image runs the official `tailscaled` and Shelf under a small init, and the author installs it on their Unraid 7 server with Tailscale Serve on ports 443 and 8443. This proves AD-2's unchecked parts: sign-in, certificates and two Serve ports on Unraid. It fixes the `/config` layout, proves the production image holds no stand-in, and writes the install notes. The author installs the container, signs the device in to Tailscale and runs the on-server checks.

## Requirements

- **E01-REQ-33 — Two processes:** The image shall run `tailscaled` in userspace mode and Shelf, both as non-root users, under one small init.
- **E01-REQ-33 — Shelf never starts the daemon:** Shelf shall neither start nor control `tailscaled` (INV-02).
- **E01-REQ-34 — Exit together:** IF `tailscaled` exits, THEN the init shall stop Shelf and exit the container.
- **E01-REQ-34 — Exit together:** IF Shelf exits, THEN the init shall stop `tailscaled` and exit the container.
- **E01-REQ-35 — Serve mapping:** The install notes shall give the Tailscale Serve commands that map HTTPS 443 to the app listener and 8443 to the files listener.
- **E01-REQ-35 — Serve persists:** WHEN the container restarts, the Serve mapping shall still hold, from Tailscale state under `/config`.
- **E01-REQ-36 — No side door:** IF another container on the server's Docker networks connects to Shelf's listener ports, THEN the connection shall fail (S1).
- **E01-REQ-36 — Trusted proxy:** The shipped sample config shall list only the local Serve proxy address in `trusted_proxies`.
- **E01-REQ-37 — Image size:** The built image shall be 150 MB or smaller, unpacked. (Amended by the author, 2026-12-25: the first limit, 60 MB, did not count Tailscale.)
- **E01-REQ-38 — Idle memory:** WHILE no request is in flight, the Shelf process shall use 100 MB of memory or less.
- **E01-REQ-39 — Unraid template:** The Unraid template shall mount `/config` read-write and one `/data/{folder}` per named folder.
- **E01-REQ-39 — No host networking:** The Unraid template shall use a bridge network, never host networking (S1).
- **E01-REQ-39 — Dropped privileges:** The Unraid template shall drop all capabilities and set `no-new-privileges` (E2).
- **E01-REQ-39 — Read-only mounts:** The Unraid template shall mount each folder read-only unless a rule grants `modify` on it.
- **E01-REQ-41 (OKR-2) — Interim install time:** WHEN the author first installs Shelf, the author shall record minutes from adding the container to seeing the folder list.
- **E01-REQ-36 — Tested on the production image:** The compose CI test for E01-REQ-36 shall run against the production image, without the stand-in.
- **E01-REQ-54 — Production Dockerfile:** The production Dockerfile shall build only `./cmd/shelf`, with story 10's release build command.
- **E01-REQ-54 — Image files:** WHEN the production image holds a path with `standin` or `deploy/dev`, or a stand-in marker string, check X-8 shall fail CI.
- **E01-REQ-54 — Image config:** WHEN the production image's entrypoint, command, environment, ports or labels name the stand-in or `STANDIN_`, check X-9 shall fail CI.
- **E01-REQ-54 — Same change:** The change that adds the production Dockerfile shall add X-8 and X-9 to `deploy/ci/check-release-exclusion.sh`.
- **E01-REQ-54 — Copied-out binary:** CI shall run checks X-2 and X-4 to X-6 on the Shelf binary copied out of the production image.
- **E01-REQ-54 — Dev stack moved:** The dev compose stack shall build Shelf from the production Dockerfile.
- **E01-REQ-54 — Dev build removed:** This story's change shall delete story 11's dev-only Shelf build file.
- **E01-REQ-55 — Config not Shelf's:** The image and install notes shall make `/config/shelf.toml` owned by a user other than Shelf's, at mode 0644 (E2).
- **E01-REQ-55 — State subfolder:** Shelf shall write only inside its state subfolder of `/config`, which holds `<state dir>/audit/`, never directly in `/config`.
- **E01-REQ-55 — Tailscale subfolder:** The container shall keep Tailscale's state in its own subfolder of `/config`, apart from Shelf's state subfolder.
- **E01-REQ-55 — Layout recorded:** The story shall fix the `/config` subfolder names and amend the spine's mounts table and `state` row to name them.
- **E01-REQ-56 (R2) — Off-box copy:** The install notes shall name an Appdata Backup of `/config` as the off-box audit copy only when its destination is off the server.
- **E01-REQ-56 — Backup retention:** The install notes shall state that the backup plugin's retention setting limits the off-box audit history.
- **E01-REQ-56 — Backup stop:** The install notes shall state that the backup plugin stops the container, which ends sessions until the next request signs in again.
- **E01-REQ-56 — Rotated files:** The install notes shall tell the operator never to move or delete rotated audit files.
- **E01-REQ-56 — Docker log settings:** The install notes shall name Unraid's Docker log size and file-count settings, which can drop stdout audit lines.
- **E01-REQ-56 — Non-blocking mode:** The install notes shall warn against Docker's `mode=non-blocking` log option, which can drop audit lines.
- **E01-REQ-56 — Optional syslog:** The install notes shall give the optional Docker `syslog` log driver over `tcp+tls`, with the audit ADR's example options.
- **E01-REQ-56 — Syslog down:** The install notes shall warn that an unreachable `tcp` or `tcp+tls` syslog host stops the container from starting.
- **E01-REQ-56 — No UDP:** The install notes shall warn against `udp://` syslog, which drops entries silently and sends them unencrypted.
- **E01-REQ-57 — Unraid Tailscale check:** WHEN the author first installs Shelf, the story shall record whether Unraid 7's per-container Tailscale integration serves 443 and 8443 to Shelf's loopback listeners.

## Invariants & Boundaries

- Binding invariants: `INV-02` (no process execution inside Shelf), `INV-10` (trusted proxies), `INV-11` (fail closed: the container exits if either process does)
- Threat rows and their negative tests here: S1 (port unreachable from another container, run on the production image), S5 (production image holds no stand-in), E2 (unprivileged users, `shelf.toml` not writable by Shelf), R2 (install notes for the off-box copy).
- Must not change: Shelf's listeners stay on localhost (story 5); the release build command (story 10); the stand-in and exclusion checks (story 11); the audit writer (story 12). No setup guide (E05) and no signed release (E05).
- Must not decide alone: dropping `tailscaled` from the image amends AD-2 and goes to the architect (Notes).

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-33 | Running container | `tailscaled` and Shelf both under non-root UIDs | `ps` inside the container |
| E01-REQ-34 | Kill `tailscaled`; then, after restart, kill Shelf | Container exits each time | Manual run in the dev stack and on Unraid |
| E01-REQ-35 | Author's phone opens `https://<host>/` | Folder list for the author's account; valid certificate | Author, on the Unraid server |
| E01-REQ-35 | `https://<host>:8443/anything` | 404 from Shelf | Author, on the Unraid server |
| E01-REQ-35 | Container restart | Both ports still served | Author, on the Unraid server |
| E01-REQ-36 (S1) | `curl` with a forged identity header from another container on the same Docker network | Connection refused | Author runs the command on the Unraid server; same test in compose CI on the production image, no stand-in |
| E01-REQ-14 on Unraid | A second, unlisted Tailscale account | Refused | Author, on the Unraid server |
| E01-REQ-37 | `docker image inspect` | Size ≤ 150 MB unpacked | CI check |
| E01-REQ-38 | Idle for 5 minutes after startup | RSS ≤ 100 MB | `docker stats` on Unraid |
| E01-REQ-39 | Template with one view-only folder | That mount is `ro` | Inspect the template and `docker inspect` |
| E01-REQ-39 (E2) | `docker inspect` of the running container | Bridge network; `CapDrop` ALL; `no-new-privileges` | Author, on the Unraid server |
| E01-REQ-41 | First install | Minutes recorded in this story's Notes | Author |
| E01-REQ-54 (S5) | Production image built in CI | X-8 and X-9 print `ok`; X-2 and X-4 to X-6 pass on the copied-out binary | CI |
| E01-REQ-54 (S5) | Fixture image with a file under `deploy/dev`; fixture image with a `STANDIN_LOGIN` environment entry | X-8 fails; X-9 fails | CI self-test |
| E01-REQ-54 | `docker compose up` after the change | Dev stack runs Shelf from the production Dockerfile; no dev-only Shelf build file remains | Manual run and repo check |
| E01-REQ-55 (E2) | `stat` inside the running container; Shelf's user tries to write and to `chmod` `shelf.toml` | Owner is not Shelf's uid, mode 0644; both attempts refused | Author, on the Unraid server; same check in compose CI |
| E01-REQ-55 | `/config` after a sign-in and a restart | No file Shelf wrote sits directly in `/config`; Tailscale state is in its own subfolder | Compose CI and author |
| E01-REQ-56 (R2) | Install notes | Each named item present: off-box destination, retention, container stop, rotated files, Docker log settings, `mode=non-blocking`, syslog `tcp+tls`, down host, no `udp` | Review checklist |
| E01-REQ-57 | First install | The finding recorded in this story's Notes, with the Unraid version | Author |

Verify: on the author's Unraid server, the author's listed account sees its folders over Tailscale, an unlisted account is refused, a forged-header request from another container cannot connect, and Shelf's user cannot write `shelf.toml`.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2), section Structural seed and operations (limits, mounts)
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Spoofing (S1) and Elevation of privilege (E2)
- security — docs/security-invariants.md, INV-02, INV-10, INV-11
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, sections How production excludes it, Negative tests and Follow-up for other tickets
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md, sections Rule set (why `/config` is split) and Consequences
- decision — _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md, sections Files, Failure rule and Off-box copy (R2)

## Notes

- The install notes also state the threat model's accepted risks: roots must not be writable by untrusted local users (hard links), mount points inside a root are followed, a signed-in unlocked device has its account's access, and the audit log should be shipped off the server (R2). The setup guide (E05) carries them forward.
- The author's steps: install the container from the template, sign the device in to Tailscale, run the Serve commands, and run the on-server checks above.
- High risk: one check beyond the criteria — if two Serve ports do not work on Unraid, stop and take it to the architect before story 8; AD-2 depends on it.
- Refined 2026-12-23: carries the follow-ups for this story from the stand-in ADR (E01-REQ-36, E01-REQ-54), the Landlock ADR (E01-REQ-55) and the audit rotation ADR (E01-REQ-56), plus the author's Unraid Tailscale check (E01-REQ-57). The stripped release flags (`-s -w`) land in story 10's release build command (E01-REQ-47), which this story's Dockerfile uses.
- Open question: separating Tailscale's state from Shelf by uid. One container run with `--user` cannot give `tailscaled` and Shelf different uids (Landlock ADR, Consequences). Until settled, Shelf's uid can read Tailscale's state on this kernel. For the author, after the E01-REQ-57 check.
- Open question: if Unraid 7's per-container Tailscale integration serves both ports to Shelf over `127.0.0.1`, should Shelf's image drop `tailscaled`? That amends AD-2 (and E01-REQ-33 to E01-REQ-35), so it goes to the architect with the finding; it would also settle the uid question above.
- Decision: 2026-12-23 — the author put the audit folder inside Shelf's state directory (`<state dir>/audit/`); this story fixes the state directory's name, `/config/state` until then (story 12).
- From story 11: COPY --chmod=0644 on a file also gives a directory it creates 0644, so a non-root Shelf cannot enter /config. Set modes in the build stage, as deploy/dev/shelf.Dockerfile does. That file is the dev-only build this story replaces.
- On-server results, 2026-12-28, on the author's server with the `edge` image:
  - E01-REQ-35: Serve maps 443 to `127.0.0.2:8080` and 8443 to `127.0.0.2:8443`, tailnet only. On the author's phone, the app opens on 443 and `:8443/anything` gives 404. Pass.
  - E01-REQ-36: from another container on the same bridge network, ports 8080 and 8443 on Shelf's address gave `Connection refused`. From another tailnet computer, port 8080 failed to connect after 90 ms, so refused, not timed out. Pass.
  - E01-REQ-14: with the author's own login taken out of `shelf.toml` for the test, Shelf answered **Forbidden** with a request ID, and the log held one audit entry with result `refused`. The config was then restored. Pass.
  - E01-REQ-33: `tailscaled` and `/shelf` run as uid 99, neither as root. Pass.
  - E01-REQ-38: Shelf's VmRSS was 16,368 kB; the limit is 100 MB. Whether it had been idle for 5 minutes was not confirmed. Pass.
  - E01-REQ-39: `bridge`, all capabilities dropped, `no-new-privileges`, and the one view-only folder mounted read-only. Pass.
  - E01-REQ-55: `shelf.toml` is `0 0 644` and Shelf's user cannot write it; `state` and `tailscale` are `99 100 700`. Pass.
  - E01-REQ-41 (OKR-2): the install was not timed. The author recalls that adding the container from the template was "pretty quick" and that it started fast.
- Not run on the server: ending `tailscaled` or Shelf by hand to see the container stop (E01-REQ-34); CI does this on the production image (`deploy/ci/check-image.sh`). After a restart, port 443 answered, and the author reported in the build session that `:8443` gave the expected 404. (Corrected 2026-12-29: this line said that 8443 was not opened again.)
- Deferred: 2026-12-28 — whether Unraid's own per-container Tailscale can serve both ports (E01-REQ-57). The two open questions above still wait for it. Epic 2 does not depend on it.
