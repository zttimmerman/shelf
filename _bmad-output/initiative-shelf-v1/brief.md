---
title: "Shelf — Product Brief"
template: brief
version: 1.5.2
status: final
created: "2026-12-05"
updated: "2026-12-22"
---

# Shelf — Product Brief

> Working name. Validated with the author. The [PRD](prd-shelf-v1/prd-shelf-v1.md) builds on this brief and holds where the two differ.

## Executive summary

Shelf is a self-hosted web file browser for browsing, viewing and managing files on a home server. It replaces filebrowser, which the author runs on Unraid and which no longer gets security fixes. The main job is opening a folder on a phone or laptop and looking at what's in it: photos, video, audio and text.

v1 is one container on Unraid 7, reached over Tailscale, which also handles sign-in. Shelf confines all file access to the folders it is given, cannot run other programs, and serves user files from a separate origin (its own port) from the signed-in UI.

It is a personal tool first, built so it can be distributed if it proves itself. OIDC login, with Pocket ID as the reference provider, comes before any wider release.

## Problem

The author runs filebrowser in Docker on an Unraid homelab, for themselves and anyone else with admin access to the server. It is now end of life. Its single maintainer declared it maintenance-only in March 2026 and [archived the repo](https://github.com/filebrowser/filebrowser) on 2026-09-01, with no further security fixes ([maintainer's post](https://hacdias.com/2026/07/28/filebrowser/)). The status quo is therefore an unpatched file server, or a migration.

filebrowser's failures came from its design more than from one-off mistakes. Of its 62 published [security advisories](https://github.com/filebrowser/filebrowser/security/advisories), most from 2026, the approximate split is:

| Class | Advisories | Design cause |
|---|---|---|
| Command execution (runner, auth hook), including a critical pre-auth RCE | ~10 | A feature that runs commands |
| Path traversal / access-rule bypass | ~11 | Hand-written path checks |
| Symlink escape | ~5 | No kernel- or `openat`-level confinement |
| Auth / session (JWT revocation, proxy-header forgery, signup privilege) | ~14 | Home-grown auth and stateless tokens |
| Stored XSS | ~3 | User content served from the app origin |

The maintainer marked two classes, the command runner and session revocation, as "will not be fixed."

**Alternatives, not yet evaluated hands-on** (as of 2026-12-05):
- **FileBrowser Quantum**: the de facto successor. It has native OIDC and no command runner, but it has 53 advisories in 2026, including repeated symlink escapes and a traversal-to-delete through public shares.
- **SFTPGo**: native OIDC and share links, but it is DB-backed, multi-protocol and AGPL.
- **copyparty**: no native OIDC (proxy headers only).
- **dufs / miniserve**: no OIDC and no share links.
- **Nextcloud-style suites**: far more than needed.
- **SFTP/SMB**: unusable for non-technical people on a phone.

**Why build rather than adopt.** Shelf starts as a personal tool. The author prefers a custom build whose design removes these bug classes structurally, and is built so it can be distributed if it works. The alternatives have not been ruled out. Any public claim that Shelf is safer than Quantum has to be earned with evidence; it cannot be assumed.

## Solution

A single static Go binary with its assets embedded and one TOML config file, shipped as a **container image for Unraid 7**. A docker-compose stack covers local development.

- **Viewing comes first:** open Shelf on a phone or laptop, browse folders with thumbnails, view images, play video and audio with seeking, and preview text, all without downloading the file first. Uploading, downloading, renaming, moving and trashing are there too. Pages are server-rendered and must work well on a phone.
- **Tailscale handles access and sign-in in v1:** Tailscale Serve provides the hostname, its two ports and HTTPS, and tells Shelf which Tailscale account is connecting. Shelf admits only the accounts listed in its config, and accepts identity headers only from the Tailscale proxy (INV-10). No custom domain, separate reverse proxy or login server is needed.
- **Two origins on one hostname:** the UI is on one port and file bytes are served from a second port through short-lived signed URLs. To the browser a different port is a different origin, so a malicious file can't reach the UI (INV-05). Cookies ignore ports, so the files port ignores cookies, and the CSRF `Origin` check compares the port (INV-07). The files port is required; Shelf refuses to start without it.
- **Thumbnails without running programs:** the server makes JPEG, PNG and GIF thumbnails in pure Go, size-limited and cached. Video tiles show a first frame decoded by the browser. Other formats get an icon.
- **Video plays in the web UI where possible:** formats the browser supports are streamed as they are. For others, such as many MKVs, ffmpeg compiled to WebAssembly runs in a sandbox inside Shelf. It repackages the video and converts unsupported audio, and can reach only the file it is handed. It starts no other program (INV-02) and needs a dependency ADR (INV-15). Video that would need full conversion is download-only in v1.
- **iPhone photos (HEIC):** Safari can show them directly. For other browsers, the same sandbox converts them.

**If the sandbox proves too slow or unsafe for MKV,** v1 pauses and the author chooses an alternative, because MKV playback is a necessity. HEIC can fall back to download in browsers that can't show it. See [Open questions](#open-questions).

The security model is in [threat-model.md](threat-model.md) and [security-invariants.md](../../docs/security-invariants.md).

## What makes it different

- **Security comes from the design.** File access is confined by Go's `os.Root`, with Landlock as a second, kernel-enforced layer where the host supports it. A check on the author's Unraid server (kernel 6.12.54) found Landlock unavailable inside a container, so v1 there relies on `os.Root` and on mounting only the folders Shelf needs. Lint rules make unsafe file and process APIs fail CI.
- **User files are kept away from the login session.** They open on a separate origin, so a malicious file can't act as the signed-in user.
- **Sessions can be revoked.** They live on the server, unlike filebrowser's stateless tokens.
- **Less code.** No command runner, archive extraction, database or SPA build chain. The thesis is that fewer features leave fewer places for bugs.
- **No passwords in Shelf.** Tailscale handles sign-in for v1; OIDC follows before any wider release.

FileBrowser Quantum has no command runner either, so that alone doesn't set Shelf apart from it.

## Who it serves

- **Primary, v1:** the author, a homelab operator running Docker on Unraid, plus anyone else with admin access to that server. They want to reach, view and manage files from a browser without running software that no longer gets security fixes. They already use Tailscale and don't run a login server.
- **Later, if v1 works:** other self-hosters with a similar setup, including those who want to give family or clients limited access.
- **Not for:** organizations that need document collaboration, office editing, sync clients or multi-tenant hosting.

## Success criteria

- **It replaces filebrowser:** the author uses only Shelf for 30 days, then removes the filebrowser container.
- **Viewing works where it matters:** on the author's phone and laptop over Tailscale, a test set of the author's own files opens in the web UI without a full download first, and seeking works in each video. The set covers JPEG, PNG, MP4 (H.264), MKV (H.264 and HEVC) and HEIC. The PRD sets the graded targets.
- **Browsing stays quick:** a folder of 1,000 files lists in under 1 second on the author's server, with thumbnails filling in afterwards.
- **Setup is short:** under 15 minutes from adding the container to viewing a file, on an Unraid 7 server already on Tailscale.
- **Only listed people get in:** automated tests show that unlisted accounts, and requests that bypass Tailscale, are refused.
- **The security rules are enforced:** every invariant that applies to v1 has an automated check. Every applicable filebrowser and Quantum advisory has a test that attempts the attack and passes only if Shelf blocks it (internal use, not a public claim).
- **Scans are clean:** `govulncheck` and `gosec` report no unresolved findings, and every suppression has a written reason.

Binary size, memory, startup time and dependency count are secondary targets for the PRD.

## Scope

**In v1**
- Browse and sort folders, with thumbnails, and search file names across a named folder, including its subfolders.
- View images, play video and audio with seeking, and preview text, all in the web UI. Repackaging video, converting audio and showing HEIC photos depend on the sandbox test.
- Upload (size-limited, atomic), download, create folder, copy, rename, move, and delete to trash.
- Multiple named folders, each with view-only or view-and-modify access per listed Tailscale account. An account with no permission for a folder can't see it.
- Tailscale sign-in, a read-only mode, and an audit log that records downloads as well as changes.
- Unraid container image and setup guide, and a docker-compose development stack.

**After v1 (v1.x)**
- Text editing.
- Full video conversion, if v1 shows it is needed.
- OIDC login with Pocket ID as the reference, required before any wider release.
- Share links, resumable uploads, and zip download of a folder.
- PDF preview, if it works safely on the files port.
- General forward-auth, a break-glass token and a hardened systemd install.

**Not planned**
- Command runner or hooks, and built-in passwords: never.
- Archive extraction: never in core.
- Launching ffmpeg or any other external program (INV-02).
- Other storage backends, sync clients and WebDAV.

## Vision

A file browser that a security-minded operator can read end to end in an afternoon and trust with their files. If it works for the author, the next step is other self-hosters: OIDC login, share links for family and clients, and published, signed releases.

## Open questions

| Question | Owner | Needed by |
|---|---|---|
| **Decided 2026-12-22:** one Tailscale device, with files on a separate port, gives viewing its separate origin (INV-05); see [AD-2](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files). | Architect | Before the first epic, alongside the sandbox test |
| Is sandboxed ffmpeg fast and safe enough, with working seeking, on the author's own H.264 and HEVC videos? Not yet tested. | Architect | Before the first epic |
| **Decided 2026-12-22:** rules name groups defined in Shelf's config, even groups of one, so INV-03 holds as written; see [AD-3](arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-3--groups-are-defined-in-shelfs-config). | Architect | Architecture |
| How are the short-lived signed viewing links authorized? INV-03 and INV-16 don't cover them yet. | Architect, with the author | Before viewing is built |
