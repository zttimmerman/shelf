---
title: "Shelf v1 — Architecture Spine"
template: arch-spine
version: 1.3.0
status: final
created: "2026-12-21"
updated: "2026-12-30"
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
- [Invariants and decisions](#invariants-and-decisions): video sandbox, files port, groups, HEIC, sessions
- [Consistency conventions](#consistency-conventions)
- [Stack](#stack): versions
- [Structural seed and operations](#structural-seed-and-operations): container and limits
- [Contract index](#contract-index)
- [Capability map](#capability-map)
- [Explicitly deferred decisions](#explicitly-deferred-decisions)
- [Open questions](#open-questions)

## Context and inherited invariants

This spine builds on the [initiative](../initiative-shelf-v1.md), its [PRD](../prd-shelf-v1/prd-shelf-v1.md) and [threat model](../threat-model.md), and inherits every rule in the [security invariants](../../../docs/security-invariants.md) (INV-01 to INV-16) unchanged. There is no parent enterprise architecture. E01 is built; E02 to E05 are not.

| OKR | Passable | Good | Decisions that serve it |
|---|---|---|---|
| OKR-1 Full switch | ≤ 2 returns to filebrowser in 30 days | 0 in 30 days | all |
| OKR-2 Short setup | 30 min | 15 min | AD-2, AD-3 |
| OKR-3 Media opens | JPEG, PNG, MP4 and H.264 MKV all; 90% of HEVC MKV | plus HEIC | AD-1, AD-4 |
| OKR-4 Quick video start | 5 s | 3 s | AD-1 |
| OKR-5 Quick listing (1,000 files) | 2 s | 1 s | Conventions: listing |

Guardrails from the PRD: zero files lost or corrupted, and memory during MKV playback within the limits under [Structural seed](#structural-seed-and-operations). Shared nouns (account, permission, session, file, detailed view, viewing link, media sandbox, audit entry) keep their PRD meaning.

## Coupling radar

Swept from the PRD's saved notes and epic map. Only cross-epic signals are listed.

| Signal | Epics | Handled by |
|---|---|---|
| One access check for every route and every file | all | AD-3, INV-03; `authz` owns it |
| Viewing links minted on the app port, honored on the files port | E02, E03, E04 | [Viewing links ADR](../decision-record-viewing-links/decision-record-viewing-links.md); `viewlink` owns the format |
| One detailed view with a stable address, opened in a new tab, with back and swipe between files | E02, E03 | E02 owns the view; E03 plugs players into it |
| Audit rail: sign-ins first, then downloads and changes | E01, E04 | INV-13; `audit` owns the format |
| Thumbnails need the HEIC decoder for HEIC files | E02, E03 | E02 shows a placeholder until E03 lands |
| Development stack needs a stand-in for Tailscale identity | E01, then all | The stand-in [ADR](../decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md) |

## Design paradigm and boundaries

**A modular monolith:** one static Go binary with two HTTP listeners, server-rendered pages, and no database. Packages live under `internal/`, and dependencies point one way, from the edges in.

```mermaid
flowchart TD
  main[cmd/shelf] --> app[web: app listener]
  main --> files[content: files listener]
  app --> ident[identity]
  app --> sess[session]
  app --> authz
  files --> vl[viewlink]
  files --> ident
  files --> authz
  files --> reqlog
  app --> vl
  app --> media
  files --> media
  main --> reqlog
  app --> reqlog
  authz --> reqlog
  app --> audit
  files --> audit
  authz --> config
  ident --> config
  app --> fsroot
  files --> fsroot
  media --> fsroot
  vl --> sess
  audit --> state
  media --> state
  main --> state
```

*Arrows point from caller to callee. `cmd/shelf` makes the thumbnail cache in `state` and hands it to `content`, which knows it only as an interface. `media --> state` is E03's, for the wasm compile cache. Nothing calls `cmd/shelf` or the listeners.*

| Module | Owns | Invariants |
|---|---|---|
| `config` | Parsing and validating the TOML file; refusing to start on anything unsafe | INV-11, INV-14 |
| `identity` | Reading Tailscale identity headers, only from the configured proxy address | INV-10 |
| `session` | In-memory sessions and their cookie, the per-session link ID, and the activity hook that files-port requests call | INV-08, AD-5 |
| `authz` | Groups, rules, the route registry and the per-file check | INV-03, AD-3 |
| `fsroot` | The only filesystem access: named roots on `os.Root`, path validation, Landlock | INV-01, INV-04, INV-12 |
| `web` | App routes, `html/template` pages, CSRF and `Origin` checks, static assets | INV-06, INV-07 |
| `content` | Files-port routes; serves bytes, whole or a range, with the content headers, for as long as the client takes them and the session is active; takes access only from a viewing link, never from a cookie or a login; makes and caches thumbnails: their key, one decode at a time, and the session check after a wait; runs the `identity` filter, so that only a trusted proxy names the source address | INV-05, INV-10, AD-2 |
| `viewlink` | Minting and verifying viewing links | INV-03, viewing links ADR |
| `media` | The table of file types; image thumbnails ([ADR](../decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)), the wazero runtime, ffmpeg jobs, Cues parsing, playlists, HEIC decoding | AD-1, AD-4, INV-02 |
| `audit` | Writing audit entries | INV-13 |
| `reqlog` | The request log, request IDs and generic error answers | INV-14 |
| `state` | All of Shelf's own files, in `/config/state` and nowhere else under `/config`: the audit log (`audit/`), the wasm compile cache and the thumbnail cache. Never receives a request-derived path: a thumbnail's key is 32 bytes | INV-01 exception |

- **Entity ownership:** the config owns accounts, groups, rules and folder names. Shelf holds sessions in memory (AD-5). Viewing links are signed and checked against the active sessions, so they need no storage of their own ([viewing links ADR](../decision-record-viewing-links/decision-record-viewing-links.md)). Files belong to the filesystem, reached only through `fsroot`. `media` receives an open file handle, never a path.
- **Auth backbone:** every request on the app port goes identity, then session, then route permission, then `authz` per file. The files port trusts only a viewing link.
- **Telemetry hooks:** each request logs its route, status and duration, which measures OKR-5 listing time. Each media job logs time to first segment, which measures OKR-4, and its peak memory, which tracks the memory guardrail.

## Invariants and decisions

### AD-1 — Repackage MKV with ffmpeg in WebAssembly, delivered as HLS

Accepted by the author, 2026-12-22, after the device test below.

- **Binds:** E03
- **Prevents:** builders choosing incompatible media delivery, or a sandbox with more access than one file.
- **Rule:**
  - Shelf runs ffmpeg as WebAssembly on wazero. A job sees one read-only file and an output pipe. It gets no directory, network or environment.
  - Shelf reads the MKV's own keyframe index (Cues) in Go and builds the HLS playlist from it.
  - One continuous job runs per playback position. Shelf cuts its output into segments at fragment boundaries. A seek outside the buffered range stops the job and starts another.
  - Video is copied. Audio the browser cannot play is converted to AAC stereo.
  - Distributed builds of Shelf are GPLv3, because the embedded go-ffmpreg package is. The author accepted this on 2026-12-21.
  - Shelf serves a master playlist for every video, never a bare media playlist (see the device test).
  - All wasm work shares a pool of 3 slots with a 128 MB cap each. Playback jobs take at most 2 slots; HEIC decodes queue for any free slot. A playback job stops after 30 s without a segment request, so paused or background tabs hold nothing; resuming starts a new job like a seek. A third playback job stops the least recently used one.
  - Shelf compiles the wasm in the background once its listeners are up. Only a play in the first seconds after the very first boot waits for it. After 10 minutes with no wasm work, the engine unloads.
  - Each job has a memory cap, a time limit and cancellation. Shelf checks the output is complete, because ffmpeg can exit with code 0 after truncating it.

**Sandbox test, 2026-12-21.** Synthetic 1080p files on a 20-thread Linux container, using go-ffmpreg v0.6.22 (ffmpeg 5.1.10) and wazero v1.12.0. The device test with the author's files follows below.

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
  - Tailscale Serve sends HTTPS port 443 to Shelf's app listener and port 8443 to its files listener. Both listen only on container loopback, at `127.0.0.2`. `trusted_proxies` stays `127.0.0.1`, the address Serve connects from. (Amended by the author, 2026-12-25: in userspace mode `tailscaled` forwards every tailnet port that Serve does not handle to `127.0.0.1`, from `127.0.0.1`, so a tailnet peer could have reached a listener there and forged a login, threat S1.)
  - The init, not Shelf, asks for the Tailscale sign-in and sets both Serve ports at every start. The sign-in link is in the container's log. (Added by the author, 2026-12-25.)
  - The files port is required. Shelf refuses to start without it (INV-11), so no fallback serves file bytes from the app port.
  - The listener decides which routes exist, never the `Host` header. The files listener ignores cookies and identity headers.
  - Shelf never starts or controls the daemon, so no process execution (INV-02) holds.
- **Why:** Browsers treat a different port as a different origin, which is what user content off the app origin (INV-05) requires. The author has one device to sign in. Unraid's built-in "Use Tailscale" option creates only one Serve mapping, resets Serve at each start, and needs root.
- **Accepted cost:** Cookies are shared across ports, so the browser also sends the session cookie to the files port. The files listener is still Shelf, scripts cannot read the cookie (INV-08), and the sandbox policy on file responses stops scripts running (INV-05). The `Origin` check for state changes (INV-07) must compare the port.

| Alternative | Why not |
|---|---|
| Two daemons in the image, two hostnames | Stronger cookie separation, but two devices to sign in and maintain |
| Tailscale's Go library inside Shelf | Links 37 modules, some importing `os/exec`, which strains INV-02 and INV-15 |
| Tailscale Services for a second hostname | The device must be tagged and an admin must approve it |

Checked: `tailscaled` runs unprivileged in a container. Signing in, certificates and two Serve ports worked on the author's Unraid server on 2026-12-28 (story 1.7).

### AD-3 — Groups are defined in Shelf's config

Accepted by the author, 2026-12-22, including groups of one. v1 has one user, the author, so the setup guide leads with a single-admin config and keeps the multi-group example as a reference.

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

Accepted by the author, 2026-12-22, after the device test below. The `gen2brain/heic` dependency still needs its INV-15 ADR before E03.

- **Binds:** E03
- **Prevents:** planning HEIC on an ffmpeg build that cannot read it.
- **Rule:** Browsers without HEIC support get a JPEG made by a libheif-based decoder on the same wazero runtime, in the shared wasm pool from AD-1. The page offers both with `<picture>`: a `<source type="image/heic">` for the original and an `<img>` for the JPEG, so the browser chooses and Shelf never reads the user agent. E03 verifies on the author's devices that browsers choose this way.
- **Why:** The tested ffmpeg build failed on all four sample HEIC files. `gen2brain/heic` v0.7.2 decoded all four; the two 12–16 megapixel photos took 2.0–2.3 s including JPEG encoding.
- **Device test, 2026-12-22:** one of the author's iPhone photos (HEIC, 4000×3000, stored upright). Conversion took 1.7 s. Chrome on the Mac cannot show the original and showed the JPEG at full size. Chrome on the iPhone showed both. The author judged the JPEG the same as the original.

### AD-5 — Sessions live in memory in v1

Accepted by the author, 2026-12-22.

- **Binds:** E01
- **Prevents:** building a session file and its key handling before anything needs it.
- **Rule:** Sessions are server-side and held in memory, so they can be revoked (INV-08). A restart drops them; the next request makes a new one from the Tailscale identity headers without asking the user anything. A session ends after 1 hour without activity or 12 hours in total; files-port requests count as activity ([viewing links ADR](../decision-record-viewing-links/decision-record-viewing-links.md)).
- **Why:** With Tailscale, sign-in needs no user action, so losing sessions on restart costs nothing. A file-backed store arrives with OIDC login, when a lost session means signing in again.

## Consistency conventions

Reviewed by the author, 2026-12-22.

| Concern | Convention |
|---|---|
| Packages and files | Lowercase single-word packages under `internal/`; one package per module above |
| Addresses | App: `/browse/{folder}/{path…}` and `/view/{folder}/{path…}`. Files port: `/f/{link}`. The folder is a configured name; no route takes a filesystem path |
| Changes | POST only, with the CSRF token and an `Origin` check that compares scheme, host and port; GET never changes state |
| Errors | Users see a short message and a request ID; details go only to the log |
| Logging | `log/slog` JSON to stdout, with a request ID; never secrets, tokens or file contents |
| Audit | JSON lines in its own file under `/config`, written through `state`: one entry per sign-in, download or change. A download is a request on a link made by the explicit download action, served as an attachment. Viewing requests (images, thumbnails, playlists, segments) are not audited |
| Times | RFC 3339 in UTC in logs and audit; the UI shows local time |
| Config | One TOML file at `/config/shelf.toml`; unknown keys are an error |
| Read-only mode | One config key, `read_only = true`, removes every change route at startup, whatever the rules allow. Part of the E01 config contract |
| Front end | `html/template`, vanilla JS and htmx served from `/static`; no inline script or style |
| Listing | Read one directory per request with no recursive walk; sort on the server |
| Tests | Each threat row an epic touches has negative tests in that epic's acceptance criteria |

## Stack

Versions checked on 2026-12-21.

| Name | Version |
|---|---|
| Go | 1.27.5 |
| wazero | v1.12.0 |
| go-ffmpreg (ffmpeg 5.1.10) | v0.6.22 |
| gen2brain/heic | v0.7.2 |
| Tailscale (stable binary) | 1.106.6 |

## Structural seed and operations

**Limits (OQ-7), accepted by the author 2026-12-22.** v1 has one user; several tabs may be open, but one or two videos play at a time.

| Limit | Target | Basis |
|---|---|---|
| Container image | ≤ 150 MB unpacked | about 98 MB today: Tailscale 79 MB, Shelf 10 MB, Alpine 8 MB. The rest is for the ffmpeg wasm and the HEIC decoder. (Amended by the author, 2026-12-25: the first limit, 60 MB, did not count Tailscale) |
| Memory, nothing playing | ≤ 100 MB; about 510 MB while one very large thumbnail is made | the engine loads on first use and unloads after 10 minutes idle. (Amended by the author, 2026-12-29 and 2026-12-30: [thumbnail decoding ADR](../decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)) |
| Memory, playing | ≤ 600 MB | engine about 170 MB, plus 3 wasm slots of 128 MB |
| Startup | ≤ 2 s to listeners ready | the wasm compiles in the background: 4.8 s on the first boot, 0.2 s from the cache after that |
| Direct Go dependencies | ≤ 10 | each one needs an ADR (INV-15) |

**Deployment.** One container on Unraid 7, running `tailscaled` and Shelf under a small init (AD-2). A docker-compose stack for development, with a stand-in for Tailscale identity (deferred to E01). No other environments in v1.

| Mount | Holds | Access |
|---|---|---|
| `/config` | Exactly three entries: `shelf.toml`, `state/` and `tailscale/`. The folder itself is root's | read-write mount |
| `/config/shelf.toml` | The config and access rules | root's, mode 0644: Shelf only reads it |
| `/config/state/` | Shelf's own files: the audit log in `audit/`, thumbnails in `thumbs/` (E02), later the wasm compile cache | Shelf's (99:100), mode 0700 |
| `/config/tailscale/` | Tailscale's state | `tailscaled`'s (99:100), mode 0700. Shelf runs as the same user, so only convention keeps it out (open, E01-REQ-57) |
| `/data/{folder}` | One mount per named folder | read-only, or read-write for folders with modify access |

- **Backups:** Shelf holds no data of its own beyond `/config`. Backing up `/config` with Unraid's usual tools is enough.
- **Scaling:** one user, one container; no horizontal scaling.
- **Cost:** no metered services.
- **Pre-ship gates:** the E05 advisory suite, and the OKR-3 and OKR-4 device run on the author's test set, both before release.

```text
cmd/shelf/          main and wiring
internal/<module>/  one folder per module above
web/templates/      html/template pages
web/static/         JS, htmx and CSS
deploy/             Dockerfile, init, Unraid template, compose file
docs/               security invariants, ADRs, setup guide
```

```mermaid
erDiagram
  ACCOUNT }o--o{ GROUP : "listed in"
  GROUP ||--o{ RULE : "granted by"
  RULE }o--|| FOLDER : "applies to"
  ACCOUNT ||--o{ SESSION : "has"
  SESSION ||--o{ VIEWING_LINK : "mints"
  VIEWING_LINK }o--|| FILE : "opens"
  FOLDER ||--o{ FILE : "contains"
  ACCOUNT ||--o{ AUDIT_ENTRY : "causes"
```

## Contract index

E01's three contracts and E02's viewing link are written. Each owning epic's `arch-epic` writes its contract; later epics link to it rather than copy it.

| Contract | Status | Owning epic | Used by |
|---|---|---|---|
| Config file schema (accounts, groups, rules, folders, ports) | [docs/config.md](../../../docs/config.md) | E01 | all |
| Route registry and permission names | [docs/routes.md](../../../docs/routes.md) | E01 | all |
| Audit entry format | [docs/audit.md](../../../docs/audit.md) | E01 | E04, E05 |
| Viewing link format and lifetime | [docs/viewing-links.md](../../../docs/viewing-links.md) | E02 | E03, E04 |
| Media playlist and segment routes | Planned | E03 | E02 (the player) |

## Capability map

| Capability | Epic | Modules | Governing decisions |
|---|---|---|---|
| CAP-1 Sign in, see permitted folders | E01 | `identity`, `session`, `authz`, `config` | AD-2, AD-3, AD-5 |
| CAP-2 Browse, sort, search | E01 | `web`, `fsroot` | Conventions: addresses, listing |
| CAP-3 View supported media | E02 | `web`, `content`, `viewlink` | AD-2, viewing links ADR |
| CAP-4 MKV and HEIC | E03 | `media`, `content` | AD-1, AD-4 |
| CAP-5 Add, copy, organize, trash | E04 | `web`, `fsroot`, `audit` | Conventions: changes, audit |
| CAP-6 Install on Unraid 7 | E01, E05 | `deploy/`, docs | AD-2, limits |

## Explicitly deferred decisions

| Decision | Owner | Revisit when |
|---|---|---|
| Development stand-in for Tailscale identity, kept out of production builds | E01 | Decided: [ADR](../decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md) |
| Landlock: required, or best-effort with a startup warning | E01 | Decided, best-effort: [ADR](../decision-record-landlock/decision-record-landlock.md) |
| Search: walk on each request, or keep an index | E01 | If search over a large folder misses 2 s. E01 walks: 1.4 s for about 111,000 entries |
| Audit log rotation and retention | E01 | Decided: [ADR](../decision-record-audit-rotation/decision-record-audit-rotation.md) |
| Pinned htmx version (vendored, checked) | E01 | Decided: [ADR](../decision-record-htmx-pin/decision-record-htmx-pin.md) |
| Thumbnail cache location, size cap and eviction | E02 | Decided: `/config/state/thumbs`, 512 MB, oldest-made first out ([review](../review-e02-security-2026-12-29.md#thumbnail-cache)) |
| Text preview size cap and encodings | E02 | Decided: the first 1 MB, as UTF-8, or UTF-16 when marked ([epic](../tickets/epic-view-media/epic-view-media.md#notes)). Shown in a frame: [ADR](../decision-record-text-frame/decision-record-text-frame.md) |
| Segment route shape and how jobs are keyed | E03 | E03 design |
| Subtitles (MKVs carry many tracks; not in the PRD) | Post-v1 | If the author asks for them |
| Trash location and retention; upload size cap and temp naming (INV-12) | E04 | E04 design |
| Memory cap per HEIC decode: 128 MB is expected to fit a 12 MP photo, but is unmeasured | E03 | E03 design; raise the cap or lower the slot count if it fails |
| Session file store | Post-v1 | With OIDC login (AD-5) |
| INV-15 ADRs for each direct dependency: wazero, go-ffmpreg and gen2brain/heic (E03); the TOML parser (E01) | E01, E03 | TOML parser decided: [ADR](../decision-record-toml-parser/decision-record-toml-parser.md). The others at the start of E03 |

## Open questions

None. The XSS follow-up (CWE-79) was closed on 2026-12-29 by the [security review before E02](../review-e02-security-2026-12-29.md). Its browser test, which loads HTML and SVG files that hold scripts, is part of E02's first story.
