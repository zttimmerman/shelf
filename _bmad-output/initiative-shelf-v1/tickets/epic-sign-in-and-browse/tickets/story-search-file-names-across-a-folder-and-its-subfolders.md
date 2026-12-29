---
id: 9
type: story
title: "Search file names across a folder and its subfolders"
parent: epic-sign-in-and-browse
covers: [E01-REQ-29, E01-REQ-30, E01-REQ-31, E01-REQ-32, E01-REQ-43]
okrs: [OKR-5]
invariants: [INV-01, INV-03, INV-04]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [8]
refined: true
hitl: true
risk: medium
---

# Search file names across a folder and its subfolders

## Description

A permitted account searches a named folder from its listing and gets matching file and folder names from it and every subfolder, never from outside it. The search walks on each request through `fsroot`; the author times a search on a large folder on their server to inform the walk-or-index decision.

## Requirements

- **E01-REQ-29 — Search names:** WHEN a permitted account searches a named folder, Shelf shall return entries in it and its subfolders whose names contain the query.
- **E01-REQ-29 — Case:** Shelf shall match the query against names without regard to letter case.
- **E01-REQ-29 — Result links:** WHEN Shelf shows a result, Shelf shall link it to its folder's `/browse/` address.
- **E01-REQ-29 — Search is GET:** Shelf shall serve search on a GET route with no side effects.
- **E01-REQ-30 — Inside the folder:** Shelf shall walk only through `fsroot` and return only entries inside the searched named folder.
- **E01-REQ-30 — No link following:** WHEN the walk meets a symlink, Shelf shall not descend through it, so a link loop cannot extend the walk.
- **E01-REQ-30 — Permission:** IF the account's rules do not grant the folder, THEN Shelf shall answer 404 to the search.
- **E01-REQ-30 — Bad query path:** IF a search request carries a bad path, THEN Shelf shall reject it as the browse route does (INV-04).
- **E01-REQ-31 — Stop on disconnect:** IF the client disconnects during a search, THEN Shelf shall stop the walk.
- **E01-REQ-43 — Result cap:** IF a search reaches 500 results, THEN Shelf shall stop the walk and say the results are partial.
- **E01-REQ-43 — Time limit:** IF a search has walked for 10 s, THEN Shelf shall stop the walk and say the results are partial.
- **E01-REQ-32 — Search time:** WHEN the author searches their largest folder on the Unraid server, the author shall record the request-log duration.
- **Query escaped:** WHEN a page shows the query or a result name, Shelf shall escape it through `html/template`.

## Invariants & Boundaries

- Binding invariants: `INV-01` (walk through `fsroot` only; no `filepath.Walk`), `INV-03` (folder by name), `INV-04` (validated paths)
- Threat rows and their negative tests here: T1, T2, I1, I5.
- Must not change: browse listing stays one directory per request (story 8). No search of file contents (PRD non-goal).

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-29 | Query matching a file three levels down | That file listed with a link to its folder | Integration test |
| E01-REQ-29 | Query differing only in letter case | Same results | Unit test |
| E01-REQ-30 (T2) | Folder holding a symlink to `/etc` and to another named folder | Neither target's entries returned | Negative test |
| E01-REQ-30 | Folder holding `loop -> .` | Walk ends; each real entry returned once | Negative test |
| E01-REQ-30 (I1, I5) | bob searches a folder only admins may see | 404 | AuthZ test |
| E01-REQ-30 (T1) | Path attack corpus on the search route | 404 each | Corpus test |
| E01-REQ-31 | Client cancels mid-walk on a large tree | Walk stops; log shows the cancel | Integration test with context cancel |
| E01-REQ-43 (D2) | Tree with 2,000 matches; fake clock passing 10 s mid-walk | 500 results with a partial notice; walk stopped with a partial notice | Integration test |
| E01-REQ-32 | Author's largest folder | Duration recorded in Notes; if over 2 s, a note to the architect | Author |
| I3 | Query `<script>alert(1)</script>` | Shown as text | Template test |

Verify: search for a known name and see it found in a nested subfolder; a symlink pointing outside the folder is never listed; the on-server search time is recorded here.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Explicitly deferred decisions (search walk or index)
- security — docs/security-invariants.md, INV-01, INV-03, INV-04
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Tampering (T1, T2) and Information disclosure (I1, I5)

## Notes

- The author's step: run one search on the largest folder on the Unraid server and record the duration here.
- On-server result, 2026-12-28 (E01-REQ-32): a search of the author's chosen folder, 111,231 entries by `find | wc -l`, took `duration_ms` 1097.573 in the request log, status 200. The limit is 2,000, so no note to the architect is due. Whether the server already held the folder in memory was not confirmed.
- Correction, 2026-12-28 (E01-REQ-32): the first timing left out folders that Shelf's user (99:100) could not open, so it covered fewer than 111,231 entries. After the author made `games/retro` readable, a second search of `media` took `duration_ms` 1363.961, status 200, with 27 folders under `comics` still unreadable. A `find` over the same tree had just run, so the server probably held much of it in memory. Still under 2,000: pass.
- On-server result, 2026-12-28 (E01-REQ-29): on the author's phone, a search in mixed case found files and folders in subfolders, the page fitted the width, and the notice about unreadable folders showed.
