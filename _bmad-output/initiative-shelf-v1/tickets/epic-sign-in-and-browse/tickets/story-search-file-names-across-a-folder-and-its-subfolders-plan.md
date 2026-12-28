---
title: 'Search file names across a folder and its subfolders'
type: feature
ticket: '9'
created: '2026-12-28'
status: built
baseline_revision: '9d679165d388864510add161e470ce6a926d7b10'
route: full
route_source: auto
risk: medium
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-search-file-names-across-a-folder-and-its-subfolders.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-29, E01-REQ-30, E01-REQ-31, E01-REQ-32, E01-REQ-43; OKR-5; INV-01, INV-03, INV-04

**Problem:** A permitted account can only find a file by opening folders one at a time.

**Approach:** Add a search box to the listing page and a GET search route. Each search walks the folder tree through `fsroot`, matches names without regard to case, and stops at 500 results, at 10 s, or when the client leaves.

**Decision (author, 2026-12-28):** A search covers the directory it starts from and everything below it, as filebrowser does. At the top of a named folder that is the whole folder. The page says which directory was searched. Addresses: `/search/{folder}` and `/search/{folder}/{path...}`, with the query in `q`.

## Boundaries & Constraints

**Always:**
- INV-01: the walk goes only through `internal/fsroot`, on the folder's held `os.Root`.
- INV-03: the search routes need `view` on `{folder}`, chosen by configured name. No access: the same 404 as for a missing folder.
- INV-04: a bad path in the address is refused as received, before `fsroot` is called, exactly as the browse route does.
- The walk never descends through a symlink. The query and every name are escaped by `html/template`.
- The query and paths never reach the log (INV-14).

**Never:**
- No search of file contents, no index (deferred until E01-REQ-32 records a miss), no change to `List`'s one directory per request.
- No links to file bytes (E02), no new dependency, no config key.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-29 | Nested match | File three levels down | Listed with its type and a link to the `/browse/` address of the folder it is in; a matching folder also links to itself | — |
| E01-REQ-29 | Case | Query differs only in case | Same results | — |
| E01-REQ-29 | Empty query | `q` missing, empty or only spaces | The page with its search box; no walk | — |
| E01-REQ-30 (T2) | Link out of the folder | To `/etc` or another named folder, its own name matching or not | Neither the link nor anything behind it is listed | — |
| E01-REQ-30 | Link inside the folder | `loop -> .` | Walk ends; each real entry once; the link itself is listed if its name matches | — |
| E01-REQ-30 (I1, I5) | Not permitted | bob searches an admins-only folder | 404 | — |
| E01-REQ-30 (T1) | Bad path | The browse route's attack corpus | 404 each | — |
| E01-REQ-30 | Start is missing, a file or a link out | — | 404 | — |
| E01-REQ-31 | Client leaves | Request cancelled mid-walk | Walk stops; one INFO `search canceled` under the request ID | — |
| E01-REQ-43 (D2) | Too many | 2,000 matches | 500 results and a partial notice | — |
| E01-REQ-43 (D2) | Too slow | 10 s of walking | What was found so far and a partial notice | — |
| E01-REQ-29 | Unreadable subfolder | Permission or I/O error below the start | Other results shown, with a notice that some folders could not be read | One WARN with the count and first cause, no path |
| E01-REQ-29 | Unreadable start | Permission or I/O error | 500 page | Cause logged without the path |
| I3 | Markup in the query | `<script>alert(1)</script>` | Shown as text | — |

</frozen-after-approval>

## Code Map

- `internal/fsroot/fsroot.go` -- `Roots.List`, `list`, `entry`, `listError`, `cause`: reuse the open flags (`O_RDONLY|O_DIRECTORY`), link handling and error sorting. Leave `List`'s behaviour alone. `os.Root` ignores `O_NOFOLLOW` from callers and follows links inside the root.
- `internal/web/listing.go` -- `Lister` (add `Search`), `browsePath`, `folderData`. `pages.go` `subfolder` (path check to share), `fail`; `web.go` `Routes`.
- `internal/web/auth_test.go` -- `fakeLister`, `routeSamples` (every route needs a sample); `listing_test.go` `rows` parses listing rows.
- `web/web.go` page constants and data types; `web/templates/pages/folder.html`; `web/static/shelf.css` hides cells by column position; `web/web_test.go` `samples` (every page needs data); `web/pagecheck` unchanged.
- `internal/fsroot/browse_test.go` -- real folders behind the app handler, with alice and bob and the path corpus. Lint lets no other package make files.
- `internal/reqlog/reqlog.go` -- the request log already has route and duration, enough for E01-REQ-32. No change.
- `cmd/shelf/run.go` -- `writeTimeout` is 60 s, above the 10 s limit. No change.

## Tasks & Acceptance

**Execution:**
- [x] `internal/fsroot/search.go`, `search_test.go` -- the walk, taking a context, a result limit and a name matcher; tests for nesting, links, loops, limit, cancel mid-walk, unreadable and vanished subfolders.
- [x] `internal/web/search.go`, `web.go`, `listing.go`, `search_test.go`, `auth_test.go` -- routes, query, 10 s limit, notices, cancel line. Time limit tested with `testing/synctest`.
- [x] `web/web.go`, `web/templates/pages/{search,folder}.html`, `web/static/shelf.css`, `web/web_test.go` -- results page and the search box on both pages, usable on a phone.
- [x] `internal/fsroot/browse_test.go` -- search over real folders: permission, corpus, links out, 2,000 matches.
- [x] `deploy/ci/check-dev-stack.sh` -- alice finds a sample file.
- [x] `docs/routes.md`, `docs/install.md` -- the contract, and the author's search timing step.

**Acceptance Criteria:**
- E01-REQ-29: Shelf shall serve search on GET with no side effects.
- E01-REQ-30: WHEN a search runs, Shelf shall return only entries inside the searched named folder.
- E01-REQ-32: WHEN the author searches their largest folder on the Unraid server, the author shall record the request-log duration in the story's Notes; over 2 s adds a note to the architect.

## Implementation Notes

- `ReadDir` on a directory opened through `os.Root` stats every entry, not only matching links. On this server's `/mnt/user` that took 14 s for 401,000 entries, against 5.8 s without. The walk opens each directory through the root, then reads it through a plain file on a duplicate of the descriptor (`openNames`).
- A canceled search answers 503 to a client that has left, so its request line does not read as a finished search with status 200.
- With an empty query nothing is read, so a missing directory shows the search box, not a 404. A bad path or a folder not permitted is still 404.

## Plan Change Log

## Review Triage Log

Pass 1, 2026-12-28: the quick lens. 0 high, 1 medium, 1 low, 1 false.

| Finding | Verdict | Route | Evidence |
|---|---|---|---|
| Lower-casing both sides misses names that differ only in case, such as `ΟΔΟΣ` and `οδος` | low | patch | True: `ToLower` keeps `ς` and `σ` apart. Runes are now folded with `unicode.SimpleFold`; tested both ways |
| The search timing steps could record a warm-cache or empty search | medium | patch | True, and the number decides walk or index. Now one search for a text no name holds, so it reads the whole folder |
| The story's Notes hold no on-server duration (E01-REQ-32) | false | reject | The author's step, which follows the merge by design |

## Design Notes

- **Walk order:** breadth first, one directory open at a time, read in batches with the context checked between them. Partial results then favour entries near the start. A single blocked disk read can overrun the 10 s, because Go cannot interrupt it.
- **Results** show name, type and location, sorted by location, then name. Only a matching symlink is stat'ed, through the root; if that fails it is left out, as the story's verify line asks. The browse page does show such links by name.
- **Swapped links:** a directory swapped for a link between being read and being opened may be followed, but `os.Root` keeps that inside the folder and the limits bound it.
- **Matching** compares lower-cased text, with spaces around the query trimmed because phone keyboards add them. Composed and decomposed accents differ; fixing that needs a dependency.
- **Cancel or time-out:** the request's own context ending means the client left; only the search's deadline ending means partial.
- **Nested named folders** are walked as ordinary subfolders, as browsing does; the startup warning covers this.

## Verification

**Commands:**
- `go vet ./... && go test ./... && go test -race ./...` -- expected: pass
- `golangci-lint run -c .golangci.yml ./...` and `deploy/ci/check-lint-gates.sh` -- expected: every check ok
- `deploy/ci/check-dev-stack.sh --local` -- expected: every check ok

**Manual checks (if no CLI):**
- The author runs one search on their largest folder on the server and records `duration_ms` (E01-REQ-32).
