---
id: 5
type: story
title: "Read a text file"
parent: epic-view-media
covers: [E02-REQ-23, E02-REQ-50, E02-REQ-51, E02-REQ-52, E02-REQ-53, E02-REQ-54, E02-REQ-55]
okrs: [OKR-1]
invariants: [INV-03, INV-05, INV-06]
context:
  - _bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md
  - _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [4]
refined: true
hitl: true
risk: high
---

# Read a text file

## Description

A text file opens in the detailed view as plain source, inside a sandboxed frame from the files port, up to its first 1 MB. The author first checks on their iPhone that framed text scrolls and reads well.

## Requirements

- **iPhone check first:** The author shall check a trial frame for scrolling and reading on their iPhone before the rest of the story is built.
- **E02-REQ-50 — Text frame:** WHEN the file is text in the type table, the detailed view shall show it in an `<iframe sandbox="">` from the files port.
- **E02-REQ-50 — Contents stay out:** The app listener shall never read a text file's contents.
- **E02-REQ-51 — Always plain:** The text route shall send every file as `text/plain; charset=utf-8`, `inline`, with the files-route headers.
- **E02-REQ-51 — Text types only:** IF a file is neither a text type nor SVG, THEN the text route shall answer the same 404.
- **E02-REQ-52 — First 1 MB:** The text route shall read no more than the first 1,000,000 bytes of a file.
- **E02-REQ-52 — Whole characters:** IF the cut falls inside a character, THEN the text route shall leave that character out.
- **E02-REQ-53 — Cut notice:** IF a text file is over 1,000,000 bytes, THEN the detailed view shall say that only the start is shown.
- **E02-REQ-54 — UTF-16:** WHEN a text file starts with a UTF-16 byte order mark, the text route shall convert it to UTF-8.
- **E02-REQ-54 — Unreadable bytes:** IF bytes are not valid in the file's encoding, THEN the text shall show a replacement character for them.
- **E02-REQ-55 — Frame policy:** Shelf shall add `frame-src <files origin>`, with no `'self'` or wildcard, to the policy on every app response.
- **Route contract:** `docs/routes.md` shall list the text route.
- **E02-REQ-55 — Nothing else changes:** Shelf shall leave every other directive of the INV-06 policy as it is.
- **E02-REQ-23 — No script runs:** IF a script in a framed text file runs in a browser, THEN the browser test shall fail the build.

## Invariants & Boundaries

- Binding invariants: `INV-03` (a link on the text route), `INV-05` (file contents only from the files port), `INV-06` (the exact policy, as the text frame ADR amends it)
- Threat rows and their negative tests here: I2, I3 (framed text).
- Must not change: a text file opened off the text route stays an attachment.
- Not here: formatted Markdown or RTF, colors, dark mode and editing. The browser chooses the text's font and colors, an accepted cost.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| iPhone check | A trial page with a long file and long lines in the frame | It scrolls and reads well; result in Notes | The author, before the build |
| E02-REQ-50 | A `.md` file | A frame with an empty `sandbox`; none of the file's text in the app page | Integration test |
| E02-REQ-51 (I2) | Every text extension, and SVG source | `text/plain; charset=utf-8`, `inline`, all headers | Header test over the table |
| E02-REQ-51 | A JPEG and a PDF on the text route; an altered link; an ended session | The same 404 | Negative test |
| E02-REQ-52, 53 | Files of 1,000,000 bytes and one more; a cut inside a character | Whole, with no notice; cut, with the notice; no broken character | Table test |
| E02-REQ-54 | UTF-8 with and without a mark, UTF-16 in both byte orders, Latin-1, random bytes | Readable text; replacement characters for the last two | Table test and fuzz test |
| E02-REQ-55 (I3) | Every app response, errors included | The exact policy, `frame-src` included | CSP header test |
| E02-REQ-55 (I3) | A frame from the app itself, or from another origin | The browser refuses it | Browser test |
| E02-REQ-23 (I2) | A framed file holding HTML, script and a form | It shows as text; no script runs; the page around it does not move | Browser test |

Verify: on the author's iPhone, a long text file scrolls and reads well in the detailed view. In CI, a framed file that holds HTML and script runs nothing.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/epic-view-media.md, section Requirements
- decision — _bmad-output/initiative-shelf-v1/decision-record-text-frame/decision-record-text-frame.md, sections Decision and Confirmation
- security — _bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md, sections Type table and Open questions
- decision — _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md, section Decision
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md, Text extensions
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Explicitly deferred decisions (text preview)
- contract — docs/routes.md
- security — docs/security-invariants.md, INV-03, INV-05, INV-06
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Information disclosure (I2, I3)

## Notes

- The author's step comes first: check the trial frame on the iPhone. If it fails, stop. The fallback is to open the text by itself on the files port, and the text frame ADR is withdrawn, so this story comes back to Sofia.
- If the browser test shows a script running in framed text, stop and return to the security review.
- High risk: one check beyond the criteria — the thorough review, with a security lens on the policy change and the text route.
