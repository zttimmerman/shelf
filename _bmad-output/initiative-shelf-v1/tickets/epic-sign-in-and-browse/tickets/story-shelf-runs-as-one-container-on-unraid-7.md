---
id: 7
type: story
title: "Shelf runs as one container on Unraid 7"
parent: epic-sign-in-and-browse
covers: [E01-REQ-33, E01-REQ-34, E01-REQ-35, E01-REQ-36, E01-REQ-37, E01-REQ-38, E01-REQ-39, E01-REQ-41]
okrs: [OKR-1, OKR-2]
invariants: [INV-02, INV-10, INV-11]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - docs/security-invariants.md
after: [6]
refined: true
hitl: true
risk: high
---

# Shelf runs as one container on Unraid 7

## Description

One image runs the official `tailscaled` and Shelf under a small init, and the author installs it on their Unraid 7 server with Tailscale Serve on ports 443 and 8443. This proves AD-2's unchecked parts: sign-in, certificates and two Serve ports on Unraid. The author installs the container, signs the device in to Tailscale and runs the on-server checks.

## Requirements

- **E01-REQ-33 — Two processes:** The image shall run `tailscaled` in userspace mode and Shelf, both as non-root users, under one small init.
- **E01-REQ-33 — Shelf never starts the daemon:** Shelf shall neither start nor control `tailscaled` (INV-02).
- **E01-REQ-34 — Exit together:** IF `tailscaled` exits, THEN the init shall stop Shelf and exit the container.
- **E01-REQ-34 — Exit together:** IF Shelf exits, THEN the init shall stop `tailscaled` and exit the container.
- **E01-REQ-35 — Serve mapping:** The install notes shall give the Tailscale Serve commands that map HTTPS 443 to the app listener and 8443 to the files listener.
- **E01-REQ-35 — Serve persists:** WHEN the container restarts, the Serve mapping shall still hold, from Tailscale state under `/config`.
- **E01-REQ-36 — No side door:** IF another container on the server's Docker networks connects to Shelf's listener ports, THEN the connection shall fail (S1).
- **E01-REQ-36 — Trusted proxy:** The shipped sample config shall list only the local Serve proxy address in `trusted_proxies`.
- **E01-REQ-37 — Image size:** The built image shall be 60 MB or smaller.
- **E01-REQ-38 — Idle memory:** WHILE no request is in flight, the Shelf process shall use 100 MB of memory or less.
- **E01-REQ-39 — Unraid template:** The Unraid template shall mount `/config` read-write and one `/data/{folder}` per named folder.
- **E01-REQ-39 — No host networking:** The Unraid template shall use a bridge network, never host networking (S1).
- **E01-REQ-39 — Dropped privileges:** The Unraid template shall drop all capabilities and set `no-new-privileges` (E2).
- **E01-REQ-39 — Read-only mounts:** The Unraid template shall mount each folder read-only unless a rule grants `modify` on it.
- **E01-REQ-41 (OKR-2) — Interim install time:** WHEN the author first installs Shelf, the author shall record minutes from adding the container to seeing the folder list.

## Invariants & Boundaries

- Binding invariants: `INV-02` (no process execution inside Shelf), `INV-10` (trusted proxies), `INV-11` (fail closed: the container exits if either process does)
- Threat rows and their negative tests here: S1 (port unreachable from another container), E2 (unprivileged users).
- Must not change: Shelf's listeners stay on localhost (story 5). No setup guide (E05) and no signed release (E05).

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-33 | Running container | `tailscaled` and Shelf both under non-root UIDs | `ps` inside the container |
| E01-REQ-34 | Kill `tailscaled`; then, after restart, kill Shelf | Container exits each time | Manual run in the dev stack and on Unraid |
| E01-REQ-35 | Author's phone opens `https://<host>/` | Folder list for the author's account; valid certificate | Author, on the Unraid server |
| E01-REQ-35 | `https://<host>:8443/anything` | 404 from Shelf | Author, on the Unraid server |
| E01-REQ-35 | Container restart | Both ports still served | Author, on the Unraid server |
| E01-REQ-36 (S1) | `curl` with a forged identity header from another container on the same Docker network | Connection refused | Author runs the command on the Unraid server; same test in compose CI |
| E01-REQ-14 on Unraid | A second, unlisted Tailscale account | Refused | Author, on the Unraid server |
| E01-REQ-37 | `docker image inspect` | Size ≤ 60 MB | CI check |
| E01-REQ-38 | Idle for 5 minutes after startup | RSS ≤ 100 MB | `docker stats` on Unraid |
| E01-REQ-39 | Template with one view-only folder | That mount is `ro` | Inspect the template and `docker inspect` |
| E01-REQ-39 (E2) | `docker inspect` of the running container | Bridge network; `CapDrop` ALL; `no-new-privileges` | Author, on the Unraid server |
| E01-REQ-41 | First install | Minutes recorded in this story's Notes | Author |

Verify: on the author's Unraid server, the author's listed account sees its folders over Tailscale, an unlisted account is refused, and a forged-header request from another container cannot connect.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md (AD-2), section Structural seed and operations (limits, mounts)
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Spoofing (S1) and Elevation of privilege (E2)
- security — docs/security-invariants.md, INV-02, INV-10, INV-11

## Notes

- The install notes also state the threat model's accepted risks: roots must not be writable by untrusted local users (hard links), mount points inside a root are followed, a signed-in unlocked device has its account's access, and the audit log should be shipped off the server (R2). The setup guide (E05) carries them forward.
- The author's steps: install the container from the template, sign the device in to Tailscale, run the Serve commands, and run the on-server checks above.
- High risk: one check beyond the criteria — if two Serve ports do not work on Unraid, stop and take it to the architect before story 8; AD-2 depends on it.
- From 1.3 (author, 2026-12-23): the kernel has no Landlock, so enforce the /config split by file ownership: tailscaled and Shelf run as different users; the Shelf user does not own shelf.toml or Tailscale's state.
- From 1.4 (author, 2026-12-23): install notes cover Appdata Backup of /config (includes /config/audit/) as the off-box audit copy; Docker syslog over tcp+tls is optional.
- Correction to the 1.3 note above (2026-12-23): one container run with --user cannot give tailscaled and Shelf different uids. Do now: shelf.toml owned by another user (e.g. root), mode 0644; Shelf writes only under its state subfolder; Tailscale state in its own subfolder. Separating Tailscale state by uid is open for this story and the author.
- From 1.2 (2026-12-23): carry the work in decision-record-dev-identity-stand-in.md, section Follow-up for other tickets (replace the dev build; image checks X-8, X-9; strip with -s -w).
- From the author (2026-12-23): check whether Unraid 7's per-container 'Use Tailscale' switch (with Serve) can serve both app 443 and files 8443 and forwards to Shelf over 127.0.0.1. If yes, consider dropping tailscaled from Shelf's image (amends AD-2); that would also settle Tailscale-state access by Shelf's uid.
- From 1.4 (2026-12-23): install notes name Unraid's Docker log size/rotation settings and warn against Docker log mode=non-blocking (it can drop audit lines on stdout).
