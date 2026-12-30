---
title: "ADR: App pages may load images and media from the files port"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-22"
updated: "2026-12-23"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
---

# ADR: App pages may load images and media from the files port

## Status
Accepted by the author, 2026-12-22, on the condition that it opens no XSS path; the Consequences section records why it does not. This record amends INV-06. The [text frame ADR](../decision-record-text-frame/decision-record-text-frame.md) later added `frame-src` for text (2026-12-29); images and media stay as decided here.

## Context
- [AD-2](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files) serves file bytes from a second port on the same host. A different port is a different origin, which INV-05 requires.
- [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating) fixes the app page policy at `default-src 'self'`. `'self'` means the app origin only, port included.
- So an app page cannot show an image, a thumbnail or a video from the files port. The browser blocks the request. CAP-3 and CAP-4 (viewing media, MKV and HEIC) cannot work, and OKR-3 fails.
- The policy exists to stop XSS in app pages (threat I3). The content headers on the files port stop XSS in user files (threat I2).
- Native HLS playback loads the playlist and every segment as media requests. Thumbnails and photos load as image requests.

## Decision drivers
1. Keep the app page policy strict against I3: no new script, style, frame or connection sources.
2. Make CAP-3 and CAP-4 work in the browser's own players, with no player library.
3. Allow exactly one extra origin, known at startup, with no wildcard.
4. Keep the change small enough to test with one header test.

## Options considered
| Option | For | Against |
|---|---|---|
| **A. Add `img-src` and `media-src` for the exact files origin** | Images and video load; scripts, styles, frames and connections stay `'self'` only | One more origin the page may load from; it must be configured correctly |
| B. Serve images and video from the app origin | No policy change | Breaks INV-05: user bytes on the app origin; reopens I2 |
| C. Show each file in a sandboxed frame from the files port, and add `frame-src` | The page never loads user bytes directly | Frames loaded with user content; player controls, swipe and back are harder; more code |
| D. Do nothing | No change | Viewing is download-only; CAP-3 and CAP-4 fail, and so does OKR-3 |

## Decision
We will add `img-src 'self' <files origin>` and `media-src 'self' <files origin>` to the app page policy. Every other directive stays as INV-06 states it. `<files origin>` is the exact scheme, host and port of the files listener, for example `https://shelf.example.ts.net:8443`. Shelf builds it at startup from two config values, `host` (the Tailscale name) and `files_port` (default 8443). The same `host`, with the optional `app_port` (default 443), gives the app origin for the INV-07 `Origin` check. (Amended 2026-12-23 by the author, with the [development identity stand-in record](../decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md); the CSP itself is unchanged.) Shelf refuses to start if `host` is missing (INV-11). The config never lists individual files.

Option A wins because it allows only passive loads from one origin, and passive loads cannot run script. Option B breaks INV-05. Option C costs more and protects nothing extra, because the files port already sends `CSP: sandbox`.

The amended INV-06 policy:

```text
default-src 'self'; script-src 'self'; style-src 'self';
img-src 'self' <files origin>; media-src 'self' <files origin>;
object-src 'none'; frame-ancestors 'none'; base-uri 'none'
```

## Consequences
- **Easier:** E02 and E03 can use plain `<img>`, `<picture>` and `<video>` elements that point at viewing links.
- **Harder:** the config must hold the right `host`. A wrong value shows broken images, not a security hole.
- **Accepted cost:** an app page can load any image or media from the files port, not only the file it shows. A viewing link still guards each file (OQ-5), so this grants no access.
- **No XSS path (the author's condition):**
  - Browsers never run script in `<img>`, SVG included, or in `<video>` and `<audio>`.
  - Script, style, frame and connection sources stay `'self'` only.
  - A file opened directly on the files port still gets `CSP: sandbox`, `nosniff` and attachment for risky types (INV-05). This record does not change them.
  - No third-party origin is allowed, so the change opens no path to send data out.
  - Injecting an `<img>` into a page still needs HTML injection, which `html/template` stops (INV-06, threat I3).
- **Residual risk, unchanged by this record:** a crafted image can target a bug in the browser's image decoder. Any image viewer has this risk. Browsers decode in a sandboxed process.
- **Follow-up work:** update INV-06 and its CSP header test when this is accepted. Add negative tests to E02: a page cannot load an image from any other origin, and a script on the files port is refused.

## Confirmation
- The CSP header test checks the exact policy above on every app page.
- The E02 browser test from the XSS follow-up loads an HTML and an SVG file with scripts and fails if any script runs.
- The security review before E02 checks this record.

## Links
- Amends [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating). Relies on INV-05, INV-07 and INV-11.
- Threats I2 and I3 in the [threat model](../threat-model.md).
- Viewing link rules (OQ-5) follow in a separate record.
