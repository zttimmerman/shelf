---
id: 8
type: story
title: "Browse and sort a permitted folder"
parent: epic-sign-in-and-browse
covers: [E01-REQ-23, E01-REQ-24, E01-REQ-25, E01-REQ-26, E01-REQ-27, E01-REQ-28]
okrs: [OKR-5]
invariants: [INV-01, INV-03, INV-04, INV-06]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [3, 6, 7]
refined: true
hitl: true
risk: high
---

# Browse and sort a permitted folder

## Description

A permitted account opens a named folder, moves into subfolders and sorts the listing, with every path validated and every read confined by `fsroot` on `os.Root`, plus Landlock as the Landlock ADR decides. The author times a 1,000-file folder on their Unraid server.

## Requirements

- **E01-REQ-23 — List a folder:** WHEN a permitted account opens `/browse/{folder}/{path…}`, Shelf shall list that directory's entries with name, type, size and modified time.
- **E01-REQ-23 — One directory:** WHEN Shelf builds a listing, Shelf shall read only that one directory, with no recursive walk.
- **E01-REQ-23 — Subfolders:** WHEN the account opens a subfolder entry, Shelf shall show that subfolder's listing at its own `/browse/` address.
- **E01-REQ-23 — Up:** WHILE the listing is below the folder's top, Shelf shall show a link to the parent directory.
- **E01-REQ-24 — Sort:** WHEN the account chooses name, size or modified time, ascending or descending, Shelf shall return the listing sorted on the server.
- **E01-REQ-24 — Folders first:** Shelf shall list folders before files in every sort order.
- **E01-REQ-24 — Default order:** WHEN no sort is chosen, Shelf shall sort by name ascending.
- **E01-REQ-24 — Sort in address:** Shelf shall keep the sort key and direction in the page address, so reload and back keep the order.
- **E01-REQ-25 — Bad path:** IF a path is invalid UTF-8, holds NUL or backslash, is absolute or has a `..` part, THEN Shelf shall answer 404 without calling `fsroot`.
- **E01-REQ-25 — No cleaning:** Shelf shall reject a bad path as received, never clean it into a good one (INV-04).
- **E01-REQ-26 — Symlink escape:** IF an entry is a symlink resolving outside its named folder, THEN `fsroot` shall refuse to open it.
- **E01-REQ-26 — No target details:** IF an entry is a symlink resolving outside its named folder, THEN Shelf shall show no size, time or type from its target (I5).
- **E01-REQ-26 — Listing through fsroot:** Shelf shall read every directory and file stat only through `fsroot` (INV-01).
- **E01-REQ-27 — Landlock self-test:** WHEN Shelf starts, Shelf shall run the Landlock self-test and apply the outcome the Landlock ADR sets.
- **E01-REQ-27 — Landlock warning:** IF the Landlock ADR sets best-effort and Landlock is unavailable, THEN Shelf shall log one startup warning.
- **E01-REQ-28 (OKR-5) — Listing time:** WHEN the author lists a 1,000-file folder on their Unraid server, Shelf shall return the page within 2 s.
- **Names escaped:** WHEN a listing shows a file name, Shelf shall escape it through `html/template` (I3).

## Invariants & Boundaries

- Binding invariants: `INV-01` (confined file access), `INV-03` (folder by name, per-file check), `INV-04` (validated paths), `INV-06` (strict pages, escaping)
- Threat rows and their negative tests here: T1, T2, I1, I3, I5.
- Must not change: no thumbnails or detailed view (E02); file names are not links to file bytes yet.
- `fsroot` is shared with story 9 and every later epic; this story owns its first version, the attack corpus and its fuzz tests.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-23 | Folder with files and subfolders | Every entry with name, type, size, modified time | Integration test |
| E01-REQ-23 | Listing request on a folder with nested subfolders | Only that one directory is read | Test with a counting `fsroot` fake |
| E01-REQ-24 | Each sort key, both directions; no sort chosen | Order matches with folders first; default name ascending; address carries the sort | Table test |
| E01-REQ-25 (T1) | Attack corpus: `..`, `%2e%2e`, double-encoded, overlong UTF-8, Unicode confusables, NUL, backslash, absolute | 404; `fsroot` never called | Corpus test |
| E01-REQ-25 (T1) | Random paths | No panic; no access outside the folder | Fuzz test on path validation and `fsroot` |
| E01-REQ-26 (T2) | Symlink inside the folder to `/etc` and to a sibling folder the account cannot see | Not opened; listing does not reveal the target's contents | Negative test |
| E01-REQ-26 (T2) | Directory swapped for a symlink during a request | No access outside the root | Race test |
| E01-REQ-26 (I5) | bob lists a subfolder of a folder only admins may see | 404 | AuthZ test |
| E01-REQ-27 (E2) | Kernel with and without Landlock | Behaviour matches the ADR; warning logged when unavailable | Startup test |
| E01-REQ-27 (E2) | Landlock active; Shelf opens a path outside the rule set by a direct syscall in a test build | Refused by the kernel | Startup self-test |
| E01-REQ-28 | 1,000-file folder on the author's server | Duration ≤ 2 s in the request log | Author reads the log line |
| I3 | File named `<img src=x onerror=alert(1)>.jpg` | Shown as text; no script runs | Template test |

Verify: on the author's server, a 1,000-file folder lists within 2 s by the request log, sorting by each key works on a phone, and the attack corpus and symlink tests pass in CI.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Consistency conventions (Addresses, Listing), section Design paradigm and boundaries (`fsroot`)
- security — docs/security-invariants.md, INV-01, INV-03, INV-04, INV-06
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Tampering (T1, T2) and Information disclosure (I1, I3, I5)

## Notes

- The author's step: time a 1,000-file folder on the Unraid server and record the request-log duration here.
- High risk: one check beyond the criteria — a security review of `fsroot` and the attack corpus against the filebrowser traversal and symlink advisory classes in the brief.
- No UX design: the listing is a plain, server-rendered table that works on a phone (epic Decision, 2026-12-22).
- From 1.3 (2026-12-23): build the narrower Landlock rules from the Landlock ADR: shelf.toml read-only (file rule: file rights only, else EINVAL), Shelf state dir read-write, no rule for Tailscale state.
- From story 5: config.Load refuses a folder path that overlaps the config file's directory, but compares paths as written. A symlinked folder path can still reach /config; check the opened root when fsroot is built.
- On-server result, 2026-12-27 (E01-REQ-28): the author's movies folder, about 3,181 subfolders by the author's count, listed with `duration_ms` 104.22 in the request log. The limit is 2,000 for 1,000 files. Pass.
- On-server result, 2026-12-27 (E01-REQ-27): `landlock unavailable`, errno 38, logged once at start, as the ADR expects on Unraid's kernel.
- On-server result, 2026-12-27 (E01-REQ-24): on the author's phone, sorting was quick and the order stayed when opening a subfolder and going back up. Size changed little in a listing of folders, which have no size and stay in name order. On 2026-12-28 the author confirmed that Size sorts the files in TV season folders.
- Decision: 2026-12-28 — the author chose a startup warning, not a refusal, when one served folder sits inside another and that widens someone's access (docs/config.md, Nested folders). Size stays a link in a listing of folders only, as in other file browsers.
