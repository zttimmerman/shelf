---
title: "ADR: Viewing links last as long as the session that made them"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-22"
updated: "2026-12-22"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ../decision-record-csp-files-port/decision-record-csp-files-port.md
---

# ADR: Viewing links last as long as the session that made them

## Status

Accepted by the author, 2026-12-22. This record answers OQ-5 and amends INV-03. The [security review before E02](../review-e02-security-2026-12-29.md#viewing-link-rules) completes it, 2026-12-29: how the fields are encoded, a signed purpose, and session activity during one long response.

## Context

- [AD-2](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files) serves file bytes from a files port that ignores cookies and identity headers. So a request on the files port needs some other proof of access.
- [INV-03](../../../docs/security-invariants.md#inv-03--authorization-is-deny-by-default) lists the only routes without a session. The files port's routes are not in that list.
- [INV-16](../../../docs/security-invariants.md#inv-16--share-links-are-signed-scoped-and-read-only) covers share links for other people, which come after v1. It does not cover a user's own viewing.
- A video can play for hours. The browser's player loads the playlist once and then fetches segments for as long as it plays.
- Two kinds of address exist. An app page address (`/view/{folder}/{path}`) is permanent and can be bookmarked. A viewing link is the address the page loads bytes from.

## Decision drivers

1. Only an account that may view a file can load its bytes (INV-03).
2. A playing video never stops because a link expired.
3. Signing out or a restart ends every link at once.
4. No new storage, and nothing secret in a URL that could act as a session.

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Link valid while the session that made it is active** | Playback keeps it alive; signing out ends it; uses the session Shelf already holds | A paused video past the idle limit needs a page reload |
| B. Link with its own fixed lifetime, for example 4 hours | Simple; independent of sessions | A long film can outlive it; a leaked link outlives signing out |
| C. Store every link in memory with its own sliding expiry | Fine-grained control | More state and code for no gain over A |
| D. Reuse share links (INV-16) | One format | Share links are for other people and post-v1; they do not end with a session |

## Decision

We will make each viewing link valid only while the session that made it is active.

- **Minting:** the app port makes a link only after `authz` allows the session's account to view the file. The page address stays permanent; each page load makes fresh links.
- **Contents:** a link holds a version, a per-session link ID, the folder name, the path and the issue time. HMAC-SHA256 signs it with a key that Shelf makes at startup and never writes down. The link ID is random and separate from the session cookie, so a link never works as a session.
- **Checking:** the files port compares the signature in constant time, then looks up the link ID among active sessions. No match, or a bad signature, gives a generic 404.
- **Scope:** one file and what Shelf makes from it: its thumbnail, its JPEG, its playlist and segments. Only GET and HEAD. Playlists use relative segment addresses, so segments carry the same link.
- **Keep-alive:** every accepted files-port request counts as session activity, so a playing video keeps its session alive.
- **Session limits (INV-08):** a session ends after 1 hour without activity, or 12 hours in total. A new session then starts quietly from the Tailscale identity (AD-5).

Option A wins because it meets all four drivers with state Shelf already holds. Option B fails driver 2 or 3, depending on its lifetime.

INV-03 gains one sentence: "The files port has no session routes. Each of its routes requires a valid viewing link, and its route registry is audited the same way."

## Consequences

- **Easier:** E02, E03 and E04 share one link format, owned by `viewlink`. Bookmarks and new tabs use page addresses, which never expire.
- **Harder:** a video paused for over an hour, or running at the 12-hour limit, stops and needs a page reload.
- **Not shareable:** a copied viewing link works only while its session lasts. Sharing with other people waits for share links (INV-16, post-v1).
- **Accepted cost:** the folder name and path are readable in the link, which is signed, not encrypted. Only the user sees it. The files port sends `Referrer-Policy: no-referrer`, and logs never contain links (INV-14).
- **Restart:** a new key and an empty session list end every link. Reloading the page fixes it.
- **Follow-up work:** amend INV-03 as above; add the link routes to the route-audit test; write fuzz tests for link parsing.

## Confirmation

Negative tests in E02, run on every build:

- A tampered, truncated or foreign-key link gives 404.
- A link from a session that signed out, timed out or predates a restart gives 404.
- A link for one file cannot fetch another file, a parent folder, or a POST.
- A link never appears in a log line.
- With a fake clock, a session that receives a segment request every few seconds stays active past 61 simulated minutes, and one that receives none ends at 60. The test takes milliseconds; no build plays real video for an hour.

## Links

- Amends [INV-03](../../../docs/security-invariants.md#inv-03--authorization-is-deny-by-default). Relies on INV-05, INV-08, INV-14 and [AD-5](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-5--sessions-live-in-memory-in-v1).
- Companion record: [App pages may load images and media from the files port](../decision-record-csp-files-port/decision-record-csp-files-port.md).
- Share links for other people stay under INV-16, after v1.
