---
title: "Shelf — Security review before E02 (view media)"
template: security-review
version: 1.3.0
status: final
created: "2026-12-29"
updated: "2026-12-29"
sources:
  - plan-e02-security-review.md
  - threat-model.md
  - ../../docs/security-invariants.md
  - arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - decision-record-csp-files-port/decision-record-csp-files-port.md
  - decision-record-viewing-links/decision-record-viewing-links.md
  - tickets/epic-view-media/epic-view-media.md
---

# Shelf — Security review before E02 (view media)

**Verdict: E02 can start.** The rules in place hold. Two of them change by ADR, both accepted by the author. Eleven gaps go into named E02 stories as acceptance criteria. Four checks still need a browser or a phone; each runs in the story that needs it.

## Table of Contents

- [Scope and system](#scope-and-system)
- [Architecture and data flows](#architecture-and-data-flows): what E02 adds
- [Key request flows](#key-request-flows): one photo, from page to bytes
- [Findings](#findings): a verdict per question, A1 to C6
- [Risk decisions](#risk-decisions): what the author accepted
- [Remediation plan](#remediation-plan): gaps per story
- [Open questions](#open-questions): browser and phone checks

## Scope and system

This review answers the 15 questions in its [plan](plan-e02-security-review.md), before E02's story files are written. The rows come from the [threat model](threat-model.md): D2, D5, I1, I2, I3, S1, T3 and TB6.

- **Reviewed:** E01's code on `main` at `2c32692`, and the design for viewing links, file responses and thumbnails.
- **Not reviewed:** MKV and HEIC (E03), change routes (E04). E02's code does not exist yet, so "fix" means an acceptance criterion.
- **Evidence:** code and documents read, and small experiments on the development server. No browser was available.

## Architecture and data flows

```mermaid
flowchart LR
  B[Browser] -- app origin --> W[web: view page]
  B -- files origin --> C[content: files listener]
  W -- mints --> V[viewlink]
  C -- verifies --> V
  V --> S[session]
  C --> F[fsroot]
  C --> M[media: thumbnail decode]
  M -- file handle --> F
  M -- 32-byte key --> T[(state: thumbs cache)]
```

New in E02: the files listener serves file contents, `media` parses untrusted images inside the Shelf process, and `state` holds a cache. File bytes cross only from the files origin to the browser.

## Key request flows

```mermaid
sequenceDiagram
  participant B as Browser
  participant A as App listener
  participant C as Files listener
  B->>A: GET /view/{folder}/{path}, with cookie
  A->>A: identity, session, folder rule
  A-->>B: page holding a new viewing link
  B->>C: GET /f/{link}
  C->>C: signature, then active session
  C->>C: open through fsroot, regular file only
  C-->>B: bytes with the content headers
```

A failure at any step on the files listener gives the same 404.

## Findings

### A. The Origin check (INV-07, T3)

| # | Item | Status | Evidence | Severity |
|---|---|---|---|---|
| A1 | Comparison for every accepted `host` and `app_port` | pass | `validHost` accepts only lower-case DNS names whose last label starts with a letter, so no browser rewrites one. `origin()` leaves out 443, as browsers do. Anything unusual, such as a trailing dot, is refused | — |
| A2 | Token and `Origin` without `SameSite` | pass | `ts.net` is on the Public Suffix List (checked 2026-12-29), so other machines on the tailnet are same-site. They cannot read the token across origins or forge `Origin`. Sending `X-CSRF-Token` needs a CORS approval that Shelf never gives. The `__Host-` prefix stops them from setting the cookie | — |
| A3 | `same-site` loads | pass | GET changes nothing, and the other page cannot read the answer. Such a page can start a sign-in or a search, or keep a session active. Searches at once are already a known gap (D2). It cannot trigger a thumbnail decode, because it cannot guess a viewing link | — |
| A4 | A sandboxed files-port page sends `Origin: null` | unverified | `TestOriginCheckUsesAppPort` refuses `null`. The sandbox should also stop the page from sending a form at all. Needs the browser test | — |

F12, a change request that signs in before it is refused, stays with E04.

### B. File responses and the page policy (INV-05, INV-06, I2, I3)

| # | Item | Status | Evidence | Severity |
|---|---|---|---|---|
| B1 | How a page shows text | gap | Decided: a sandboxed frame from the files port ([ADR](decision-record-text-frame/decision-record-text-frame.md)) | medium |
| B2 | Which types are `inline`, and how the type is chosen | gap | No rule existed. Go's `http.ServeContent` guesses a missing type from the contents, and `mime.TypeByExtension` reads the server's own tables. [Table below](#type-table) | medium |
| B3 | SVG in `<img>` | unverified | Browsers never run script in `<img>`. Whether an SVG's own styles survive `default-src 'none'` needs the browser test | — |
| B4 | More headers on files routes | gap | [List below](#headers-on-every-files-route) | low |
| B5 | `<files origin>` is one exact origin | pass | Built by `FilesOrigin()` from validated config; `TestHeadersOnEveryResponse` checks the exact policy | — |

#### Type table

The type comes from a fixed table in Shelf, by the file name's extension without case. It never comes from the contents, from the server's tables or from a guess. Every response sets it explicitly.

| Group | Sent as | Disposition |
|---|---|---|
| Images: JPEG, PNG, GIF, WebP, AVIF, BMP | their own type | `inline` |
| Video and audio that browsers play | their own type | `inline` |
| Text, and source such as HTML, XML and CSS, on the text route | always `text/plain; charset=utf-8` | `inline` |
| SVG as a picture | `image/svg+xml` | `attachment`. An `<img>` ignores this; opening the link itself downloads the file |
| Everything else, PDF included | `application/octet-stream` | `attachment` |

#### Headers on every files route

The INV-05 headers, plus:

- `Referrer-Policy: no-referrer`, as the viewing links ADR requires.
- `Cache-Control: no-store`, so that no copy outlives the session. App pages already send it.
- `Cross-Origin-Resource-Policy: same-site`, so that no page outside the tailnet can embed a file. The app is same-site with the files port, so it still can.

### C. New in E02

| # | Item | Status | Evidence | Severity |
|---|---|---|---|---|
| C1 | Where thumbnails are decoded | gap | Decided: Go's own decoders, in the Shelf process ([ADR](decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)) | high |
| C2 | Limits for one decode | gap | Measured: a 0.36 MB file takes 725 MB and 14.7 s with no limits. The ADR limits memory, file size, time and decodes at once, and checks memory before any is used | high |
| C3 | Thumbnail cache | gap | Decided [below](#thumbnail-cache) | medium |
| C4a | Viewing link encoding | gap | The ADR lists the signed fields but not how they are joined. Go's base64 decoder also accepts line breaks and more than one spelling of the same bytes (tested). [Rules below](#viewing-link-rules) | medium |
| C4b | Opening the file again | gap | `fsroot` cannot open a file for reading yet. A plain open of a named pipe waits for a writer, and would hold the request | medium |
| C5a | Slow clients on long streams | gap | `writeTimeout` is 60 s for a whole response, so a film would be cut off. Tested: `readTimeout` does not end a long response, and a write limit can be renewed as data flows | medium |
| C5b | A session during one long response | gap | The viewing links ADR counts a request as activity once. An MP4 can play for hours from one request, so its session can end while it plays, and the next seek fails | medium |
| C6 | Identity headers on the files listener (F13) | gap | `content.Handler` does not run `identity.Filter`, so a forged `X-Forwarded-For` would reach `identity.SourceIP` | medium |

#### Thumbnail cache

Decided by the author, 2026-12-29: in `/config/state/thumbs`, at most 512 MB, oldest-made first out.

- **Key:** SHA-256 over a format version, the folder name, the path, the size and the modified time, each with its length in front. `state` takes the key as 32 bytes, never as text, so no path can reach it (INV-01).
- **Access (I1):** the files listener verifies the link and opens the file before it looks in the cache. An entry is only ever found by someone who may already view that path.
- **Writes:** a temp file, then a rename. If the cache cannot be written, Shelf still serves the thumbnail.
- **GET stays free of side effects (INV-07):** a cache entry changes nothing that a user can see.
- **Backups:** the install guide says how to leave the folder out.

#### Viewing link rules

These complete the [viewing links ADR](decision-record-viewing-links/decision-record-viewing-links.md) and change nothing in it.

1. The signed bytes are a version, a purpose, the link ID, the issue time, the folder name and the path. The folder name and the path each have their length in front, so no two sets of fields give the same bytes.
2. The purpose is `view` for now. E04's audited download gets its own, so a viewing link cannot be turned into a download that skips the audit, or the reverse.
3. The signature covers every byte before it. Shelf refuses a link longer than 8 KB, and one that does not encode back to exactly the same text.
4. Only after the signature passes does Shelf read the fields, look up the session and check the path with `ValidPath`.
5. `fsroot` opens without waiting, then checks on the open file that it is a regular file.
6. Every failure is the same 404, with the same headers.

#### Long responses

- Each write renews a 60 s write limit. A client that accepts nothing for 60 s loses the connection, and a paused player asks again from where it stopped.
- While bytes flow, Shelf counts activity in the session at least once a minute. If the session has ended, the response stops.

#### Identity on the files listener

The files listener runs `identity.Filter` with the same `trusted_proxies` as the app listener, because Tailscale Serve is the peer on both. It may believe only `X-Forwarded-For`, and only for the source address in an audit entry. It never reads the login: a viewing link is the only proof of access.

## Risk decisions

All accepted by the author, 2026-12-29.

| Risk | Why | Revisit |
|---|---|---|
| Untrusted JPEG, PNG and GIF files are parsed inside the Shelf process | Memory-safe decoders under hard limits ([ADR](decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md)) | When a format is added |
| Idle memory can reach about 200 MB while one thumbnail is made (about 510 MB since the ADR was amended on 2026-12-30) | It is brief, and only for large images | E03 |
| No limit on how many files one account streams at once (D2) | In v1 only the author's account signs in | Before a wider release |
| Shelf cannot style framed text | The price of keeping file contents out of app pages | If the author asks for formatted previews |

## Remediation plan

Every row becomes acceptance criteria, with its negative tests. The author owns them all; the milestone is the story.

| Story | Gap | Action | Priority |
|---|---|---|---|
| 1 Open a photo | C4a | The viewing link rules, with fuzz tests for the parser | high |
| 1 | C4b | A regular-file open in `fsroot`; tests with a named pipe, a directory, and a link that leads out | high |
| 1 | B2, B4 | The type table and headers, and a test over every type and every files route | high |
| 1 | C6 | `identity.Filter` on the files listener; a forged login and a forged address change nothing | high |
| 1 | A4, B3 | The browser test, on every build. A tool that is not already on the CI runner is pinned, with an ADR if INV-15 needs one | high |
| 2 Play video and audio | C5a, C5b | Long responses as above, tested with a fake clock and a stuck client | high |
| 3 Thumbnails | C1, C2 | The ADR's limits and tests | high |
| 3 | C3 | The cache, with tests for the cap, a full disk, and two accounts with different folders | medium |
| 5 Read a text file | B1 | `frame-src` and the frame; the iPhone check comes first | high |
| E03 | C1 | A thumbnail decode takes one slot of the shared pool | medium |

## Open questions

| Question | Who answers | When | If the answer is no |
|---|---|---|---|
| Does script stay off in HTML, SVG and framed text, and is `Origin` `null` (A4, B1, B3)? | Browser test | Story 1; framed text in story 5 | Stop and return to this review |
| Do SVG files draw in an `<img>` when sent as `attachment`, with their own styles (B3)? | Browser test | Story 1 | They look plain, or an ADR allows inline styles on SVG responses |
| Does video seek on the iPhone with `no-store` (B4)? | The author, on the phone | Story 2 | Use `private, no-cache` for video |
| Does framed text scroll and read well on the iPhone (B1)? | The author, on the phone | Start of story 5 | Open the text by itself on the files port |
