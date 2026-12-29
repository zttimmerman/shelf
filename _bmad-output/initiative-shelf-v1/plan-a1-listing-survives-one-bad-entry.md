---
title: 'A listing survives one bad entry, and has limits (A1)'
type: bugfix
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: '642806bdd0912c13bc249c5c6be9510f82f17d2d'
route: 'full'
route_source: 'auto'
risk: 'medium'
review: 'quick'
review_source: 'pinned'
lenses_ran: ['quick']
review_loop_iteration: 0
context: ['docs/security-invariants.md', 'docs/routes.md']
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** One entry whose stat fails turns a whole folder listing into a 500 (F1; seen on Unraid's user share as `stale file handle`). `List` also takes no context and has no limit, so a slow or huge directory runs to the 60 s write timeout and costs about 1.8 KB per entry. A search silently drops a matching link whose target cannot be read (F17).

**Approach:** `List` reads in batches, keeps an entry it cannot stat as `unknown`, counts it, and stops at an entry limit or when its context ends. The page shows what was read and says what is missing. Search counts unreadable link targets with its unreadable folders.

**Success signal:** a folder with mode 0444 lists its names with a 200, and the `fsroot` tests pass repeatedly with `TMPDIR` on `/data`.

## Boundaries & Constraints

**Always:**
- INV-01: only `internal/fsroot` touches files. Entries are still statted relative to the opened directory's descriptor, never by a path outside the root (threat T2).
- INV-04: path validation is unchanged.
- INV-14: logs hold a count, the first cause and the request ID, never a path, name or query. Pages never give the cause.
- A link that leads out, dangles or is absolute stays a plain `link`, is never counted as unreadable, and shows nothing about its target (I1, I5).
- An entry that vanished during the listing is left out and not counted.
- If the directory itself cannot be opened or read, the answer is still 404 or 500 as today.
- **Decision (2026-12-29):** one listing stops at 10,000 entries or after 10 s, then shows what it read with a notice.

**Never:** a new dependency, a config key for the limits, paging, retries on `ESTALE`, or a change to search's own limits. No fixes for other retrospective findings.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| F1 | One bad entry | stat of one entry fails, not `ENOENT` | 200; it is listed by name as `unknown`, with no size or time; all others in full; a notice | One WARN with count and cause |
| F1 | Readable, not enterable | mode 0444 directory | 200; every name listed as `unknown`; a notice | As above |
| F1 | Unreadable link target | link inside the folder, target gives `EACCES` | Listed as `link`; counted; a notice | As above |
| F1 | Limit | more entries than the limit | 200; exactly the limit; a notice | None |
| F1 | At the limit | exactly the limit | 200; all; no notice | None |
| F1 | Slow | the time limit passes | 200; what was read; a notice; never "This folder is empty" | None |
| F1 | Client leaves | request context canceled | Reading stops within one batch; status 503 | INFO `listing canceled` |
| F17 | Search, unreadable link target | matching link, target gives `EACCES` | Not a result; counted; a notice | The existing WARN |
| F17 | Search, link out or dangling | matching link | Not a result; not counted | None |

</frozen-after-approval>

## Code Map

- `internal/fsroot/fsroot.go` -- `List`, `list`, `Entry`, `Kind`, `listError` (`ErrNotFound` or a fault), `cause` (drops the path). Change `list`; reuse `entry` and `listError`.
- `internal/fsroot/search.go` -- `Found` is the shape to mirror; `searchBatch` is the batch size to share; `read` drops a link at the `s.root.Stat` error. Leave `openNames` alone.
- `internal/web/listing.go` -- `Lister` interface, `folderData`. `internal/web/pages.go` -- `list` handler. `internal/web/search.go` -- the handler whose timeout, cancel and notice handling `list` should follow.
- `web/web.go` `FolderData`, `web/templates/pages/folder.html` -- need `Notices`, as `SearchData` and `search.html` have. The `notice` style exists.
- Tests: `internal/fsroot/{fsroot,search,browse,landlock}_test.go`, `cmd/shelf/run_test.go:336`, `internal/web/auth_test.go` (`fakeLister`), `internal/web/{listing,search}_test.go`, `web/web_test.go`. Only `internal/fsroot` tests may make files (lint).
- Go 1.27 `os.(*File).ReadDir(n)` on a file from an `os.Root` stats each entry by descriptor. When one stat fails it returns the entries before it and a `*fs.PathError` with `Op` `fstatat` and the entry's name last in `Path`. It has already moved past that entry, so the next call goes on after it.

## Tasks & Acceptance

**Execution:**
- [x] `internal/fsroot/fsroot.go` -- add `Kind` `Unknown` (`"unknown"`) and `Listing{Entries, Limited, Unreadable, Cause}`; make it `List(ctx, name, p, limit) (Listing, error)`, returning what it read with `ctx`'s error; read in batches and carry on past an entry fault -- F1
- [x] `internal/fsroot/search.go` -- count a link target's fault in `Unreadable`, and update the comments -- F17
- [x] `web/web.go`, `web/templates/pages/folder.html` -- `Notices` on the listing page; no "empty" message when there is a notice -- F1
- [x] `internal/web/listing.go`, `pages.go`, `search.go` -- limits, notices, log lines, 503 on cancel; the search notice and log line name links too -- F1, F17
- [x] Tests above -- a test for every matrix row; `TestUnreadableDirectory`'s 0400 case now lists names -- the old expectation was the bug
- [x] `docs/routes.md` -- listing limits, `unknown`, notices and log lines; search's unreadable links -- it is the contract

**Acceptance Criteria:**
- WHEN `TestRace` and `TestLinkRace` run, no listing shall show anything from outside the folder.
- WHEN a 1,000-file folder is listed, the page shall come within 2 s (OKR-5).
- WHEN the `fsroot` tests run 20 times with `TMPDIR` on `/data`, they shall all pass.

## Implementation Notes

- 2026-12-29: `searchBatch` became `readBatch`, shared by `List` and `Search`. The WARN line and the notice of a search now say "folders or links".
- 2026-12-29: `fsroot` tests with `TMPDIR` on `/data` (shfs): 20 runs passed, four times, the last one on the final code. No real `stale file handle` came up; permission faults stand in for it in the tests.

## Plan Change Log

## Review Triage Log

**Pass 1, quick (2026-12-29):** 0 high, 1 medium, 2 low, 0 false, 0 maybe-false.

| Finding | Verdict | Route | Evidence and action |
|---|---|---|---|
| A link whose target passes through an unreadable folder before it leaves (`closed/../../x`) is counted as unreadable | low | patch (docs) | Real: `os.Root` opens each part in turn, so `EACCES` comes before the escape. Shelf cannot tell where such a link leads, it stays a plain `link`, and nothing about the target shows. Rare, and detecting it would need a second path resolver, so the docs say it instead |
| The time limit is checked only between batches, so slow link stats can take a listing far past 10 s | low | patch | Real: up to 128 `root.Stat` calls had no check between them. The context is now checked before each one, and the docs say that a batch is not interrupted |
| A complete listing can be called partial when the deadline passes during its last batch | medium | patch | Real: `ReadDir` gives `io.EOF` only on the next call. A disk that spins up makes this likely on Unraid. The notice now says that entries may be missing, which holds in both cases |

## Design Notes

- The resume after a failed stat depends on how `ReadDir` behaves, not on its documentation. The alternatives are worse: `Root.Lstat` per entry walks the path again each time and loses the held descriptor, and `Root.OpenRoot` can hang on a FIFO swapped in. The mode-0444 test fails if a Go update changes this. An error that does not match exactly is a fault of the directory, as today.
- A partial listing is sorted only among the entries read, which come in the filesystem's order. The notice must not suggest otherwise.

## Verification

**Commands:**
- `go vet ./... && go test ./...` -- expected: pass
- `TMPDIR=<new directory on /data> go test -count=20 ./internal/fsroot` -- expected: pass
- `go test -run '^$' -fuzz '^FuzzList$' -fuzztime 30s ./internal/fsroot` -- expected: pass
- `golangci-lint run -c .golangci.yml` -- expected: no issues (in CI if it is not installed here)
