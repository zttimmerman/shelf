---
title: "Shelf v1 — Initiative PRD"
template: prd
version: 1.5.2
status: final
created: "2026-12-21"
updated: "2026-12-22"
sources:
  - ../brief.md
  - ../threat-model.md
  - ../../../docs/security-invariants.md
---

# Shelf v1 — Initiative PRD

## Table of Contents

- [Problem and users](#problem-and-users): why Shelf exists and who v1 serves
- [OKRs](#okrs): how v1 is graded
- [Scope and non-goals](#scope-and-non-goals): in, conditional, later, never
- [Invariants](#invariants): rules every epic inherits
- [Shared nouns and seams](#shared-nouns-and-seams): common terms and outside systems
- [Journeys](#journeys): end-to-end flows
- [Capabilities Matrix](#capabilities-matrix): capabilities mapped to epics and OKRs
- [Epic map](#epic-map): the split and the first epic
- [Deferred decisions and risks](#deferred-decisions-and-risks): open questions and owners

## Problem and users

This PRD is for the architect, the product owner and the coding agents that build Shelf v1. It builds on the [product brief](../brief.md), the [threat model](../threat-model.md) and the [security invariants](../../../docs/security-invariants.md).

The author runs filebrowser on an Unraid homelab. Its maintainer archived it on 2026-09-01, with no further security fixes. Staying means running an unpatched file server.

Shelf v1 is a new web file browser that replaces it. **The top priority is viewing images and video in the web UI**, on a phone or a laptop, without downloading the file first.

Where this PRD and the brief differ, this PRD holds. The main differences: v1 does not ship with download-only MKV, and it adds file copy, search in subfolders and download auditing.

- **Serves in v1:** the author, and anyone else with admin access to the server. They already use Tailscale and run no login server.
- **Does not serve:** organizations that need document collaboration, office editing, sync clients or multi-tenant hosting.

## OKRs

**Objective 1: Shelf replaces filebrowser for the author.**

| ID | Measure | Today | Passable | Good | Excellent | How and when measured | Epics |
|---|---|---|---|---|---|---|---|
| OKR-1 — **Full switch** | Times the author goes back to filebrowser | Every use | 2 or fewer in 30 days | 0 in 30 days | 0 in 90 days | The author's tally, read on day 30 and day 90 | All |
| OKR-2 — **Short setup** | Time from adding the container to viewing a file | Not measured | 30 min | 15 min | 5 min | Timed run of the setup guide, before release | E01, E05 |

**Objective 2: The author's images and video open in the web UI.**

| ID | Measure | Today | Passable | Good | Excellent | How and when measured | Epics |
|---|---|---|---|---|---|---|---|
| OKR-3 — **Media opens** | Share of the author's test files that open on phone and laptop without a full download, with working seeking in video | Not measured | 100% of JPEG, PNG, MP4 (H.264) and MKV (H.264); 90% of MKV (HEVC) | 100% of those formats, plus HEIC | Good, plus video that needs full conversion | Manual run of the test set, before release | E02, E03 |
| OKR-4 — **Quick video start** | Time from play to first frame, over Tailscale | Not measured | 5 s | 3 s | 1 s | Timed on the test set, before release | E02, E03 |
| OKR-5 — **Quick listing** | Time to list a folder of 1,000 files | Not measured | 2 s | 1 s | 0.3 s | Timed on the author's server, before release | E01 |

The test devices are the author's iPhone or iPad and Mac, using Chrome.

**Counter-metrics**
- **Files lost or corrupted by Shelf** stays at 0. This keeps the full switch (OKR-1) honest.
- **Server memory during MKV playback** stays within the limit the architect sets after the sandbox test. This keeps quick video start (OKR-4) honest.

## Scope and non-goals

**In v1**
- Browse and sort folders, with thumbnails.
- Search file names across a named folder, including its subfolders. Search does not cover file contents.
- View images, play video and audio with seeking, and preview text, in the web UI.
- Upload, download, create folder, copy, rename, move, and delete to trash.
- Named folders with view-only or view-and-modify access per listed Tailscale account.
- Tailscale sign-in, a read-only mode, and an audit log that records downloads as well as changes.
- The separate files port is required: Shelf refuses to start without it (decided 2026-12-22).
- Unraid 7 container image, setup guide and docker-compose development stack.

**Conditional on the architect's sandboxed ffmpeg test**
- MKV playback for H.264 and HEVC video, by repackaging, with conversion of unsupported audio. The author calls MKV "a necessity", so download-only MKV does not meet the v1 goal.
- HEIC viewing in browsers that cannot show it directly. If the test fails, HEIC is a download there. Browsers on iOS are expected to show it directly.

**Later (v1.x)**
- OIDC login, required before any wider release.
- Full video conversion, if v1 use shows a need.
- Share links, resumable uploads, folder zip download, text editing and PDF preview.
- General forward-auth, a break-glass token and a hardened systemd install.

**Never**
- A command runner, hooks or built-in passwords.
- Launching ffmpeg or any other external program.
- Archive extraction in core.

**Not planned**
- Other storage backends, sync clients and WebDAV.

## Invariants

Every epic inherits the [security invariants](../../../docs/security-invariants.md) as written. That file holds the full rules and checks. This PRD adds none. Changing one requires an ADR that the author reviews.

| Invariants | First enforced in |
|---|---|
| Confined file access (INV-01), no process execution (INV-02), deny-by-default access (INV-03), validated paths (INV-04) | E01 |
| Strict app pages (INV-06), server-side sessions (INV-08), trusted proxies only (INV-10), fail closed at startup (INV-11) | E01 |
| CSRF protection (INV-07), audit of sign-ins (INV-13), no leaked secrets (INV-14), minimal dependencies (INV-15) | E01 |
| User content off the app origin (INV-05) | E02 |
| Bounded, atomic writes (INV-12), audit of file changes (INV-13) | E04 |
| Strict OIDC (INV-09), signed share links (INV-16) | After v1 |

An epic that touches a threat includes the negative tests that the [threat model](../threat-model.md) names for that threat.

## Shared nouns and seams

| Noun | What it is | Major states | Record held by |
|---|---|---|---|
| Account | A Tailscale login listed in the config | Listed, unlisted | Identity: Tailscale. Listing: Shelf config |
| Named folder | A served folder, chosen by name | Available, unavailable | Shelf config |
| Permission | An account's access to a named folder | None, view-only, view-and-modify | Shelf config |
| Session | A signed-in account's server-side state | Active, expired, revoked | Shelf |
| File | A user file inside a named folder | Present, in trash | Server filesystem |
| Detailed view | The app page for one file, with its own address | None | Shelf |
| Viewing link | A short-lived signed URL for one file's bytes on the files port | Valid, expired | Shelf |
| Media sandbox | The WebAssembly ffmpeg instance that handles one file | Running, finished, stopped at a limit | Shelf |
| Audit entry | One log line for a sign-in event, a download or a change | Written | Audit log |

```mermaid
flowchart LR
  B[Browser] -->|requests over HTTPS| T[Tailscale Serve]
  T -->|account identity, app port and files port| S[Shelf]
  S <-->|files in named folders only| U[Unraid filesystem]
  S <-->|one file's bytes| M[Media sandbox]
```

*Tailscale and Unraid sit outside Shelf. The media sandbox runs inside it.*

| Seam | What crosses | Who owns the other side |
|---|---|---|
| Tailscale Serve | Account identity, HTTPS, and the app and files ports on one device | Tailscale, configured by the operator |
| Unraid | Mounted folders and the container template | The server operator |
| Browser | Pages, file bytes and supported formats | The browser vendor |

## Journeys

- **UJ-1 — View a folder of media:** The author opens a permitted folder on their phone (E01). They open a photo or video in the detailed view (E02), or an MKV (E03). They move to the next or previous file, return to the folder, or open the detailed view in a new tab (E02).
- **UJ-2 — Tidy files:** The author searches for a file (E01). They copy, move or rename it, or delete it to trash (E04). The audit log records each change (E04).
- **UJ-3 — Replace filebrowser:** The author installs Shelf from the setup guide (E05), uses only Shelf for 30 days, then removes filebrowser.

## Capabilities Matrix

| ID | Capability | Owning Epics | OKRs Moved |
|---|---|---|---|
| CAP-1 | Sign in with a listed Tailscale account and see only permitted folders | E01 | OKR-1, OKR-2 |
| CAP-2 | Browse, sort and search files | E01 | OKR-1, OKR-5 |
| CAP-3 | View images, video, audio and text the browser supports | E02 | OKR-1, OKR-3, OKR-4 |
| CAP-4 | Play MKV and show HEIC through the sandbox | E03 | OKR-1, OKR-3, OKR-4 |
| CAP-5 | Add, copy, organize and trash files | E04 | OKR-1 |
| CAP-6 | Install Shelf on Unraid 7 | E01, E05 | OKR-1, OKR-2 |

## Epic map

**Gate before E01:** the architect runs the MKV sandbox test (OQ-1) on the author's own H.264 and HEVC files, in Chrome on iOS and macOS. The architect also answers the separate-origin question (OQ-4). **First epic: E01**, because every other epic needs sign-in and confined file access. If the MKV sandbox test fails, v1 pauses and the author chooses from the options the architect brings.

### E01: Sign in and browse
- **Owns:** CAP-1, CAP-2, CAP-6 (container image). **Moves:** OKR-1, OKR-2, OKR-5.
- **Delivers:** a container on Unraid 7 where a listed account signs in through Tailscale, then browses, sorts and searches permitted folders.
- **Check:** an unlisted account is refused, and a listed account sees only its permitted folders.
- **Needs:** nothing from another epic.

Saved for this epic:
- The docker-compose development stack.

### E02: View media
- **Owns:** CAP-3. **Moves:** OKR-1, OKR-3, OKR-4.
- **Delivers:** images, video, audio and text in the web UI, with thumbnails, for formats the browser supports.
- **Check:** an MP4 plays and seeks on the author's phone without a full download.
- **Needs:** E01, and the separate files port (OQ-4).

Saved for this epic:
- Swiping between files in the detailed view "would be nice".
- The user can go back to the folder from the detailed view.
- The detailed view can be clicked open into a new tab.

### E03: MKV and HEIC
- **Owns:** CAP-4. **Moves:** OKR-1, OKR-3, OKR-4.
- **Delivers:** MKV playback, and HEIC in browsers that cannot show it. This epic is conditional on the MKV sandbox test (OQ-1).
- **Check:** an H.264 MKV and an HEVC MKV play and seek on the author's phone and Mac.
- **Needs:** E02.

### E04: Manage files
- **Owns:** CAP-5. **Moves:** OKR-1.
- **Delivers:** download for every permitted account. Accounts with view-and-modify access also get upload, create folder, copy, rename, move, and delete to trash.
- **Check:** an interrupted upload leaves no partial file under the final name, and the audit log records each download and change.
- **Needs:** E01, and the files port from E02 for downloads.

### E05: Replace filebrowser
- **Owns:** CAP-6 (setup guide and release readiness). **Moves:** OKR-1, OKR-2.
- **Delivers:** the setup guide, and a suite that attempts every applicable filebrowser and FileBrowser Quantum advisory.
- **Check:** Shelf blocks every attack in the suite, and the timed setup run meets the short setup target (OKR-2).
- **Needs:** E01 to E04.

## Deferred decisions and risks

| ID | Decision or question | Owner | Needed by |
|---|---|---|---|
| OQ-1 — **MKV sandbox test** | Can sandboxed ffmpeg play the author's H.264 and HEVC MKVs safely in Chrome on iOS and macOS, with working seeking? | Architect | Before E01 |
| OQ-2 — **MKV alternative** | If the MKV sandbox test fails, v1 pauses. Which alternative replaces the sandbox? A separate converter container would need a security review. | Author, from the architect's options | Only if the test fails |
| OQ-3 — **Browser format support** | Do the author's devices play HEVC and show HEIC directly, as expected? | Architect | During the MKV sandbox test |
| OQ-4 — **Separate origin for files** | **Decided 2026-12-22:** one Tailscale device, with files on a separate port; see [AD-2](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files). | Architect | Before E01, alongside the MKV sandbox test |
| OQ-5 — **Viewing link rules** | **Decided 2026-12-22:** a viewing link works only while the session that made it is active, and playback keeps that session alive; see the [viewing links ADR](../decision-record-viewing-links/decision-record-viewing-links.md). | Architect, with the author | Before E02 |
| OQ-6 — **Accounts and groups** | **Decided 2026-12-22:** rules always name a group defined in Shelf's config, even a group of one, so INV-03 holds as written; see [AD-3](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-3--groups-are-defined-in-shelfs-config). | Architect | Before E01 |
| OQ-7 — **Secondary targets** | What limits apply to binary size, memory, startup time and dependency count? The brief left these to the PRD, and none are set yet. | Architect | Architecture |

| Risk | What is being done |
|---|---|
| Shelf cannot get a separate origin for files on Unraid, so in-browser viewing is blocked and v1 does not ship | Answered by OQ-4: one Tailscale device with a separate files port |
| MKV playback proves too slow or unsafe in the sandbox, so v1 misses a necessity | The test runs before anything is built |
| Some HEVC files do not play after repackaging | The test uses the author's own files, and OKR-3 allows 10% to miss at the Passable band |
| Landlock is unavailable in containers on the author's server | Confined file access (INV-01) is the main control, and the container mounts only the folders it serves |
