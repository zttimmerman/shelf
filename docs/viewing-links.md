# Viewing links

A viewing link is the address a page loads a file from, on the files port: `https://<host>:<files_port>/f/{link}`. It is the only proof of access that the files listener takes (INV-03). The [viewing links ADR](../_bmad-output/initiative-shelf-v1/decision-record-viewing-links/decision-record-viewing-links.md) decided this, and the [security review before E02](../_bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md#viewing-link-rules) set the rules. This page is the contract. `internal/viewlink` is the only code that knows the format.

A page's own address, `/view/{folder}/{path...}`, is permanent and can be bookmarked. A viewing link is not: each page load makes a new one.

## Format

`base64url(fields || HMAC-SHA256(key, fields))`, with no padding, at most 8,192 characters. The fields come in this order, with every integer big-endian:

| Field | Bytes |
|---|---|
| Version | 1 byte, `1` |
| Purpose | `uint16` length, then `view` |
| Link ID | `uint16` length, then the ID |
| Issue time | `int64`, nanoseconds since 1970. No two links share one, so no two links are the same |
| Folder name | `uint16` length, then the name from the config |
| Path | `uint16` length, then the path inside the folder |

- Every text has its length in front, so no two sets of fields give the same bytes.
- **Key:** 256 random bits, made when Shelf starts, and never written down.
- **Link ID:** 256 random bits, made with the session. It is neither the session ID nor the CSRF token, and works as neither.
- **Not encrypted:** whoever has a link can read the folder name and the path in it.

## Minting

Only the app listener mints, with `Links.Mint`, after `authz` has allowed the session's account to view the folder and `fsroot` has opened the file. A page that shows no file contents holds no link. If the folder name and path do not fit in a link, the page answers 500 and the log says why.

## Checks

`Links.Verify` makes these checks in order. The files listener gives the same 404 whichever one fails.

1. The link is at most 8,192 characters.
2. It decodes, and encodes back to exactly the same text. Line breaks, padding, percent-encoding and other spellings of the same bytes are refused.
3. The signature matches, in a constant-time comparison. No field is read before this.
4. The version is `1`, and the fields fill the signed bytes exactly.
5. The purpose is `view`.
6. The session with this link ID is active. This counts as activity in it.

Then the files listener checks the path with `fsroot.ValidPath`, and `fsroot` opens it: a regular file inside the folder, and nothing else. A signature proves only that Shelf made the link, not that the path is still good.

## Lifetime

A link works while the session that minted it is active. That session ends after 1 hour without activity, 12 hours after it began, when a request with its cookie comes from another login, or when Shelf restarts. Each accepted files request counts as activity, and so does each piece of a file that is sent (`Links.Activity`), so a page that keeps loading files, or plays a long one, keeps its session. A response stops within a minute of the session's end. When a link has ended, reloading the page makes a new one.

The access rules are read only at the start, and a restart ends every link, so no link outlives the rule that allowed it.

## Scope

- A link opens its own file, and what Shelf makes from that file, by GET or HEAD. It names no other file and no folder.
- The files listener ignores cookies and logins. Whoever has the link has the file, for as long as the link works.
- **Another use needs another purpose.** E04's audited download gets its own, so that a viewing link cannot become a download that skips the audit, or the reverse.
- **Another route** that takes a link has it as the first element after `/f/`, as in `/f/{link}/...`. The registry and its authorizer then check it the same way.

## Never in a log

No link, and no part of one, goes into a log line, an audit entry or an error answer (INV-14). The request log names the route, `GET /f/{link}`, and never the address.
