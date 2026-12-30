---
title: "ADR: App pages show text in a frame from the files port"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-29"
updated: "2026-12-29"
sources:
  - ../../../docs/security-invariants.md
  - ../review-e02-security-2026-12-29.md
  - ../decision-record-csp-files-port/decision-record-csp-files-port.md
---

# ADR: App pages show text in a frame from the files port

## Status

Accepted by the author, 2026-12-29. This record amends INV-06, and the [files-port CSP ADR](../decision-record-csp-files-port/decision-record-csp-files-port.md), which kept frames at `'self'`.

## Context

- E02 previews text files as plain source, each at an address of its own that can open in a new tab.
- [INV-05](../../../docs/security-invariants.md#inv-05--user-content-never-runs-on-the-app-origin) allows file bytes only from content routes, so not in an app response.
- [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating) lets app pages load images and media from the files port, but not frames or fetches.
- The files-port CSP ADR rejected frames for images and video, where plain elements work. Text has no such element.

## Decision drivers

1. A file's contents never become part of an app page, whatever they hold.
2. The preview has a stable address, a way back to the folder, and next and previous.
3. The policy opens as little as possible.

## Options considered

| Option | For | Against |
|---|---|---|
| **A. A sandboxed frame from the files port** | The browser's origin boundary contains the text; the app listener never reads the file | One more policy source; Shelf cannot style the text |
| B. Escaped text inside the app page | Best looks; no frame | Breaks INV-05. One escaping mistake puts a file's markup on the app origin. The CSP is a weak backup there: htmx acts on plain HTML attributes, so injected markup could send requests with no script |
| C. Send the tab to the files port | No rule change | No way back, no next or previous; a reload fails once the session ends |
| D. Fetch the text with script and insert it | Can be styled | Needs `connect-src` and CORS on the files port, so app script could read any file response |

## Decision

We will show text in a frame that loads a viewing link from the files port.

- The app page policy gains one directive, `frame-src <files origin>`. It has no `'self'` and no wildcard. Every other directive stays.
- The frame is `<iframe sandbox="">`: the attribute is empty, so nothing is allowed back.
- The files port sends the text as `text/plain; charset=utf-8`, `inline`, with every INV-05 header. That holds for source files such as `.html` too: a text type never gets its own media type.
- `/view/{folder}/{path}` is the address. The app page around the frame holds the name, the navigation and the notice that the text is cut at 1 MB.
- The directive joins the policy with the text story, not before.

Option A is the only one that meets all three drivers.

## Consequences

- **Easier:** the app listener still never reads file contents.
- **Accepted cost:** the browser chooses the text's font and colors, so there is no dark mode.
- **No XSS path:** the framed response is plain text, on another origin, with `CSP: sandbox` and `nosniff`. A sandboxed frame cannot navigate the page around it.
- **Residual risk:** HTML injected into an app page could show a frame, but only from the files port, and only with a valid viewing link.
- **Not a precedent:** the parked formatted previews turn file contents into HTML. They need their own review.

## Confirmation

- The CSP header test checks the exact policy, `frame-src` included, on every app response.
- A header test checks `text/plain`, `inline` and the INV-05 headers for every text type, `.html` and `.svg` source included.
- The browser test frames a text file that holds HTML and script. It fails if any script runs.
- The author checks scrolling and reading on their iPhone first, before the rest of the story is built. If it fails, option C is the fallback, and this record is withdrawn.

## Links

- Amends [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating). Relies on INV-03 and INV-05.
- Threats I2 and I3 in the [threat model](../threat-model.md). Question B1 in the [review](../review-e02-security-2026-12-29.md).
