# Plan: security review before E02 (view media)

The architecture spine asks for this review under Open questions, "XSS follow-up". This is the plan, not the review. Status: done, 2026-12-29; the verdicts are in the [review](review-e02-security-2026-12-29.md).

## When it runs

**Now: the author has agreed the E02 story list, and the story files are not written yet.** Two of its questions (B1 and C1 below) can change an invariant or the threat model, and with it the acceptance criteria of the text and thumbnail stories. The rest confirms rules that are already written.

- **Who:** Winston (`bmad-agent-architect`, security review), in a fresh chat, with the author. Only the author can accept a change to an invariant.
- **Method:** read the code and documents. There is no browser on the development server, so each question that needs one becomes a browser test in E02's first story.
- **Output:** `review-e02-security-<date>.md` in this folder, with a verdict per question; an ADR for each rule that changes; the threat model's rows updated; the spine's open question closed.

## A. The port-aware Origin check (INV-07, T3)

Already built in E01 (`internal/web/csrf.go`). `TestOriginCheckUsesAppPort` refuses the files port, `null`, repeated and look-alike origins. E02 adds no change route, so **this part cannot change an E02 story**. It must be settled before E04.

| # | Question | Where to look |
|---|---|---|
| A1 | Is the comparison right for every accepted `host` and `app_port`, including the default port, which browsers leave out? | `config.go`, `origin()` |
| A2 | `ts.net` is on the Public Suffix List, so the files port and every other machine on the tailnet are *same-site* with the app, and `SameSite=Lax` does not hold them back. Are the token and `Origin` enough by themselves? | `csrf.go`, `session.go` |
| A3 | `crossSiteLoad` stops only `Sec-Fetch-Site: cross-site`. Does a `same-site` load from the files port or another tailnet machine do any harm? | `auth.go` |
| A4 | Does a sandboxed page on the files port send `Origin: null`, so that the check refuses it? | Browser test |

F12 (a change request with no session signs in before it is refused) is known, and stays with E04.

## B. The files-port CSP change (INV-05, INV-06, I2, I3)

| # | Question | Why it matters |
|---|---|---|
| **B1** | **How can a page show text?** The author wants plain source, for `.txt`, `.md`, `.rtf` and other common text types, at an address of its own that can open in a new tab. A modal is a later enhancement. Every way to show it inside an app page found so far meets a rule. Text in the app page puts file bytes in an app response, and INV-05 says that they come only from content routes. A frame or a fetch from the files port needs `frame-src` or `connect-src`, which the CSP ADR keeps at `'self'`. Opening the file by itself on the files port is allowed and fits "an address of its own", but has no Shelf page around it: no link back to the folder, no next or previous. | **Blocks the text story.** Any choice but the last needs an ADR |
| B2 | Which types may be `inline` on the files port, and which are always `attachment`? Is the type from a fixed table by file extension, never from the file's content? | Sets the header test's table |
| B3 | Does an SVG shown with `<img>` stay harmless, and does it still draw under `default-src 'none'`? | SVG support |
| B4 | Do files-port responses also need `Cross-Origin-Resource-Policy`, `Cache-Control` and `Referrer-Policy: no-referrer`? The viewing links ADR requires only the last. A cached file can outlive the session. | More headers on every files route |
| B5 | Does `<files origin>` stay one exact origin, built from config, in the policy sent? | Header test exists; confirm |

## C. What E02 adds that no review has covered

| # | Question | Why it matters |
|---|---|---|
| **C1** | **Where are images decoded for thumbnails?** The threat model says that untrusted media is parsed only inside the WebAssembly sandbox (TB6). That sandbox arrives in E03. Decoding in E02 means Go's own decoders, inside the Shelf process. | **Blocks the thumbnail story.** Amend TB6, or move thumbnails after E03 |
| C2 | Which limits hold for one decode: file size, pixels, time, how many at once? Are the pixels checked before memory is used? | D5 tests |
| C3 | The thumbnail cache: place, size cap, eviction. What is a cache key made from, since `state` may never receive a request-derived path? Can one account get a thumbnail through another's entry? | Deferred decision in the spine; INV-01, I1 |
| C4 | Is the viewing link safe as designed: encoding of the signed fields, no ambiguity between them, one 404 for every failure, the file opened again through `fsroot` on each use? | Fuzz and negative tests |
| C5 | A streamed file needs a longer write limit than today's 60 s. What still stops a slow client? | D2 |
| C6 | The files listener must run `identity.Filter` (F13). Which address, if any, may it then believe? | First story |

## Done when

- Every question has a verdict: holds, fix in a named story, or an ADR.
- The author has accepted or refused each ADR, B1 and C1 above all.
- C3's place, cap and eviction are decided.

## Prompt for the fresh chat

> /bmad-agent-architect Run the security review planned in `_bmad-output/initiative-shelf-v1/plan-e02-security-review.md`. Settle B1 and C1 with me first.
