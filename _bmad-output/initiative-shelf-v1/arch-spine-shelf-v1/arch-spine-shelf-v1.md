---
title: "Shelf v1 — Architecture Spine"
template: arch-spine
version: 1.0.0
status: draft
created: "2026-12-21"
updated: "2026-12-22"
sources:
  - ../brief.md
  - ../prd-shelf-v1/prd-shelf-v1.md
  - ../threat-model.md
  - ../../../docs/security-invariants.md
---

# Shelf v1 — Architecture Spine

## Table of Contents

- [Context and inherited invariants](#context-and-inherited-invariants): what this builds on
- [Coupling radar](#coupling-radar): cross-epic notes
- [Design paradigm and boundaries](#design-paradigm-and-boundaries): modules and dependency direction
- [Invariants and decisions](#invariants-and-decisions): sandbox, hostnames, accounts
- [Consistency conventions](#consistency-conventions)
- [Stack](#stack): versions
- [Structural seed and operations](#structural-seed-and-operations): container and limits
- [Contract index](#contract-index)
- [Capability map](#capability-map)
- [Explicitly deferred decisions](#explicitly-deferred-decisions)
- [Open questions](#open-questions)

## Context and inherited invariants
<!-- open -->

This spine builds on the [PRD](../prd-shelf-v1/prd-shelf-v1.md) and inherits every rule in the [security invariants](../../../docs/security-invariants.md). There is no code yet.

## Coupling radar
<!-- open -->

## Design paradigm and boundaries
<!-- open -->

## Invariants and decisions
<!-- open -->

### AD-1 — Repackage MKV with ffmpeg in WebAssembly, delivered as HLS

[ASSUMPTION: proposed, awaiting the author's decision and the device test]

- **Binds:** E03
- **Prevents:** builders choosing incompatible media delivery, or a sandbox with more access than one file.
- **Rule:**
  - Shelf runs ffmpeg as WebAssembly on wazero. A job sees one read-only file and an output pipe. It gets no directory, network or environment.
  - Shelf reads the MKV's own keyframe index (Cues) in Go and builds the HLS playlist from it.
  - One continuous job runs per playback position. Shelf cuts its output into segments at fragment boundaries. A seek outside the buffered range stops the job and starts another.
  - Video is copied. Audio the browser cannot play is converted to AAC stereo.
  - Distributed builds of Shelf are GPLv3, because the embedded go-ffmpreg package is. The author accepted this on 2026-12-21.
  - Each job has a memory cap, a time limit and cancellation. Shelf checks the output is complete, because ffmpeg can exit with code 0 after truncating it.

**Sandbox test, 2026-12-21.** Synthetic 1080p files on a 20-thread Linux container, using go-ffmpreg v0.6.22 (ffmpeg 5.1.10) and wazero v1.12.0. The author's own files and devices have not been tested.

| Question | Result |
|---|---|
| Repackage a 10 s segment, audio copied | 0.26–0.28 s at the start, middle and end of a 10-minute, 8 Mbps file |
| Repackage a 10 s segment, AC3 5.1 converted to AAC | 2.1–2.4 s with ffmpeg's fast AAC coder (3.6–4.1 s with the default coder) |
| Three conversions at once | No measurable slowdown per job |
| Continuous conversion | About 5× real time |
| Playback in desktop Chrome 159 (Linux), H.264, no player library | Starts in about 40 ms from prepared segments; seeks in 36–320 ms; no dropped frames; crosses a join between two jobs |
| Joins between two continuous jobs | No missing or duplicate video frames; no audio gaps. Running a separate job per segment instead leaves audio gaps of up to 0.11 s |
| HEVC 10-bit with DTS audio | Repackages. Playback **not tested**: this Chrome has no HEVC decoder |
| Reads of `/etc/passwd`, `/proc`, `..` paths; HTTP and TCP; writes | All refused |
| Playlist and concat files disguised as MKV | Refused |
| 40 randomly corrupted files | No crash or hang |
| Time limit | Job stopped at 3.0 s |
| Memory | About 170 MB resident with the engine loaded; 390 MB peak for one job in the test harness, which buffers all output. A 32 MB cap truncated output silently; 64 MB and 128 MB worked |
| Engine start | 4.8 s the first time, 0.2 s from the compile cache |

**Device test with the author's files, 2026-12-22.** Two episodes, prepared in advance and served over the home network. The server timings come from a separate on-demand run.

| File | Server time, first 6 s segment | Mac, Chrome 159 | iPhone, Chrome 159 (iOS 27.2), with a master playlist |
|---|---|---|---|
| Kingdom S01E01: H.264 1080p, AC3 5.1 converted to AAC | 1.2–2.9 s | First frame 219 ms; 6 seeks, 293–642 ms | First frame 390 ms; seek 334 ms |
| Law & Order S01E01: HEVC 10-bit 720p, AAC copied | 0.02–0.04 s | First frame 154 ms; 6 seeks, 158–403 ms | First frame 271 ms; 4 seeks, 488–1091 ms |

On the Mac, Chrome reports HLS as `maybe` and HEVC and H.264 in MP4 as `probably`. It played both through the browser's own HLS support, with no player library.

**The iPhone needs a master playlist.** Served as a bare media playlist, the iPhone's player (which every iOS browser uses) fetched the same segment up to about 440 times after a seek, and seeks took 9–35 s or never finished. Ruled out one at a time: the network (fetch() on the phone pulled the same segments at 70–196 Mbit/s), the `Content-Security-Policy: sandbox` and `nosniff` headers (removing them changed nothing), the segment layout (ffmpeg's own HLS muxer output failed the same way), and keyframes (every Kingdom segment opens on an IDR). Safari on the Mac seeked the bare playlist in 130 ms, and Apple's sample stream, which has a master playlist, seeked in 29 ms on the same phone. Adding a one-variant master playlist with `BANDWIDTH`, `AVERAGE-BANDWIDTH`, `CODECS`, `RESOLUTION` and `FRAME-RATE` fixed it, with no change to the segments or headers.

So Shelf always serves a master playlist. It computes the codec string from the `avcC`/`hvcC` box and the bandwidth from segment sizes, which it knows from the Cues index and the bitrate before transcoding. `BANDWIDTH` must stay at or above the real peak, so for converted output Shelf estimates high. The INV-05 headers stay on every media response, playlists included; the test showed they do not get in the way.

Law & Order's HEVC segments open on CRA frames (open GOP), not IDR. The iPhone still seeked them in 0.5–1.1 s. That is slower than H.264, but fits Passable.

**Against quick video start (OKR-4):** these are server times, without the network. Copied audio fits Good (3 s). Converted audio fits Passable (5 s), and Good is tight, because the first segment cannot be shorter than the file's keyframe spacing.

### AD-2 — One Tailscale device, with a separate port for files

Accepted by the author, 2026-12-22. The PRD, brief and threat model now say "separate origin" or "files port" instead of two hostnames.

- **Binds:** E01, E02, E05
- **Prevents:** identity headers reaching Shelf by another route, and user files opening on the app's origin.
- **Rule:**
  - The image holds the official `tailscaled` binary. A small init runs one copy, unprivileged and in userspace mode, next to Shelf. If either process exits, the container exits.
  - Tailscale Serve sends HTTPS port 443 to Shelf's app listener and port 8443 to its files listener. Both listen only on container localhost.
  - The listener decides which routes exist, never the `Host` header. The files listener ignores cookies and identity headers.
  - Shelf never starts or controls the daemon, so no process execution (INV-02) holds.
- **Why:** Browsers treat a different port as a different origin, which is what user content off the app origin (INV-05) requires. The author has one device to sign in. Unraid's built-in "Use Tailscale" option creates only one Serve mapping, resets Serve at each start, and needs root.
- **Accepted cost:** Cookies are shared across ports, so the browser also sends the session cookie to the files port. The files listener is still Shelf, scripts cannot read the cookie (INV-08), and the sandbox policy on file responses stops scripts running (INV-05). The `Origin` check for state changes (INV-07) must compare the port.

| Alternative | Why not |
|---|---|
| Two daemons in the image, two hostnames | Stronger cookie separation, but two devices to sign in and maintain |
| Tailscale's Go library inside Shelf | Links 37 modules, some importing `os/exec`, which strains INV-02 and INV-15 |
| Tailscale Services for a second hostname | The device must be tagged and an admin must approve it |

Checked: `tailscaled` runs unprivileged in a container up to the sign-in prompt. **Not checked:** signing in, certificates and two Serve ports on Unraid.

### AD-3 — Groups are defined in Shelf's config

[ASSUMPTION: proposed, awaiting the author's decision]

- **Binds:** all
- **Prevents:** one epic checking accounts while another checks groups.
- **Rule:** The config lists groups of Tailscale logins, and rules that give a group view-only or view-and-modify access to a named folder. An account's access is the union of the rules for its groups. No matching rule means no access. Code outside the authorization module never compares logins.
- **Why:** This satisfies deny-by-default access (INV-03) as written, so it needs no ADR. OIDC groups can feed the same rules after v1.

```toml
[groups]
admins = ["alice@example.com"]
family = ["bob@example.com"]

[[rules]]
group  = "admins"
folder = "media"
access = "modify"

[[rules]]
group  = "family"
folder = "media"
access = "view"
```

### AD-4 — HEIC uses its own WebAssembly decoder

[ASSUMPTION: proposed, awaiting the author's decision]

- **Binds:** E03
- **Prevents:** planning HEIC on an ffmpeg build that cannot read it.
- **Rule:** Browsers without HEIC support get a JPEG made by a libheif-based decoder on the same wazero runtime, under the same limits.
- **Why:** The tested ffmpeg build failed on all four sample HEIC files. `gen2brain/heic` v0.7.2 decoded all four; the two 12–16 megapixel photos took 2.0–2.3 s including JPEG encoding.

## Consistency conventions
<!-- open -->

## Stack
<!-- open -->

Versions checked on 2026-12-21.

| Name | Version |
|---|---|
| Go | 1.27.5 |
| wazero | v1.12.0 |
| go-ffmpreg (ffmpeg 5.1.10) | v0.6.22 |
| gen2brain/heic | v0.7.2 |
| Tailscale (stable binary) | 1.106.6 |

## Structural seed and operations
<!-- open -->

## Contract index
<!-- open -->

## Capability map
<!-- open -->

## Explicitly deferred decisions
<!-- open -->

## Open questions
<!-- open -->

- **App page policy blocks the files origin.** INV-06 fixes the app CSP at `default-src 'self'`, which stops app pages loading images and video from another origin. It needs `img-src` and `media-src` entries for the files origin, so it needs an ADR. Author; before E02.
- **XSS follow-up (CWE-79).** Cross-site scripting is CWE-79, at or near the top of MITRE's CWE Top 25 for years, and stored XSS through files from the app origin was one of filebrowser's advisory classes. In v1, four layers stop it on every file response: the separate files port, `CSP: sandbox`, `nosniff`, and attachment for risky types. App pages are covered by `html/template` and the INV-06 CSP. The follow-up: E02 adds a browser test that uploads HTML and SVG files containing scripts and fails if any script runs or reaches the app port, and the security review before E02 checks the port-aware `Origin` check (INV-07) and the image and media CSP change above. Author with the architect; before E02.
- **Viewing link rules (OQ-5).** INV-03's public route list and INV-16 do not cover viewing links. This also needs an ADR. Architect with the author; before E02.
- **Device playback (OQ-3).** H.264 and HEVC pass on the author's Mac (Chrome, Safari) and iPhone (Chrome) when served with a master playlist. HEIC is untested on any device; the iPad is untested. Author with the architect; before E01.
