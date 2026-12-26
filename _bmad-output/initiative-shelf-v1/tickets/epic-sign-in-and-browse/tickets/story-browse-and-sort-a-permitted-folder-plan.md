---
title: 'Browse and sort a permitted folder'
type: feature
ticket: '8'
created: '2026-12-26'
status: built
baseline_revision: '65fa0740738cfbe8b2015be61c7aebf3a65061d0'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-browse-and-sort-a-permitted-folder.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-23, E01-REQ-24, E01-REQ-25, E01-REQ-26, E01-REQ-27, E01-REQ-28; OKR-5; INV-01, INV-03, INV-04, INV-06

**Problem:** A permitted account can open a named folder, but the page shows only its name. `internal/fsroot` can check a folder at startup and nothing else, and Shelf has no Landlock layer.

**Approach:** Build the first real `fsroot`: one held `os.Root` per named folder, strict path validation, and a one-directory listing. Show it as a sortable, server-rendered page that works on a phone. At startup, apply the Landlock ADR's rule set and self-test.

**Decision (author, 2026-12-26):** Double-encoded forms (`%252e%252e`) and Unicode look-alikes of `..` are ordinary file names after HTTP's one decode, so `fsroot` may be asked for them. They still answer 404 unless an entry has exactly that name. This narrows the story's attack-corpus row.

## Boundaries & Constraints

**Always:**
- INV-01: directories and file stats are read only through `internal/fsroot`, on `os.Root`. Landlock is a second layer and never replaces it.
- INV-03: the folder is chosen by configured name, after `authz` allows it.
- INV-04: a bad path is refused as received, never cleaned.
- INV-06: pages come from `web.RenderPage`; names are escaped by `html/template`.
- A bad path, a missing one, a file, and a link out of the folder all get the same 404 (I1, I5).
- Landlock follows the ADR's startup table and rule set exactly: best-effort only when the kernel cannot give it, refuse to start when it half works.

**Never:**
- No links to file bytes, thumbnails or detailed view (E02). No search or recursive walk (1.9). No change route (E04).
- No new dependency (no `golang.org/x/sys`), config key or Landlock setting.
- No general exception for `unsafe` or raw syscalls: one named file only.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-23 | List | Folder with files and subfolders | Each entry's name, type, size, modified time; subfolders link to their own `/browse/` address; Up link below the top | — |
| E01-REQ-23 | One directory | Nested subfolders | One directory read per request | — |
| E01-REQ-24 | Sort | `sort` = name, size or time; `dir` = asc or desc; none or unknown | Folders first in every order; default name ascending; the address carries the sort | Unknown value: default |
| E01-REQ-25 (T1) | Bad path | Invalid or overlong UTF-8, NUL, backslash, absolute, `..`, `%2e%2e` | 404, `fsroot` not called | — |
| E01-REQ-25 (T1) | Look-alike name | `%252e%252e`, `．．` | 404; never leaves the folder. A real folder with that exact name opens | — |
| E01-REQ-25 (T1) | Random paths | Fuzz | No panic, nothing from outside the folder | — |
| E01-REQ-26 (T2, I5) | Link out of the folder | To `/etc`, or a sibling folder | Listed by name as a link, with no size, time, target type or address; opening it: 404 | — |
| E01-REQ-26 (T2) | Race | Directory swapped for a link during requests | Nothing from outside the folder | — |
| E01-REQ-26 (I5) | Not permitted | bob, a subfolder of an admins-only folder | The same 404 | — |
| E01-REQ-23 | Unreadable directory | Permission or I/O error | 500 page | Cause logged under the request ID, without the path |
| E01-REQ-27 (E2) | Landlock enforced | ABI returned, self-test read refused with `EACCES` | INFO `landlock enforced` with ABI and rule count; serves | — |
| E01-REQ-27 | Unavailable | `ENOSYS`, `EOPNOTSUPP`, `EPERM` | One WARN `landlock unavailable` with the reason; serves | — |
| E01-REQ-27 | Half-working, or not enforced | A step fails, or the self-test read is not refused | ERROR naming the step or result | Refuses to start |
| I3 | Markup in a name | `<img src=x onerror=alert(1)>.jpg` | Shown as text | — |

</frozen-after-approval>

## Code Map

- `internal/fsroot/fsroot.go` -- only `Check`, used by `cmd/shelf/run.go` and `run_test.go`. Replace it with roots that open once and stay open.
- Go 1.27.5 `os.Root`: a directory opened through it stats entries relative to its descriptor (`file_unix.go`, `newUnixDirent`), so `ReadDir` plus `Info` is race-safe. The escape error is unexported and holds no `syscall.Errno`. Opening a FIFO blocks unless `O_DIRECTORY` is set.
- `internal/web/pages.go` `folder`, `web.go` `Routes`/`Options`, `auth.go` `authorize` (uses `{folder}`) and `fail` (500 with a logged cause).
- `internal/authz/routes.go` `Handler` -- already answers 404 for a non-canonical path. `{name...}` patterns pass the audit. No change.
- `internal/authz/grants.go` -- the only place that reads rules; the "may any group modify this folder" answer goes here.
- `web/web.go` `FolderData`, `web/templates/pages/folder.html`, `web/static/shelf.css`, `web/web_test.go` (sample data per page), `web/pagecheck` (unchanged).
- `internal/web/auth_test.go` -- `newEnv`, `routeSamples`; every env needs a fake lister.
- `internal/config/config.go` `exposed` -- compares folder paths as written. The check on opened roots is new, in `fsroot`.
- `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/main.go` -- raw-syscall pattern to copy.
- `.golangci.yml` (depguard `no-exec`, forbidigo "INV-02 exec"), `deploy/ci/check-lint-gates.sh` (`golangci_sha256`, `banned_imports`, fixtures) -- the gates that block `unsafe` and raw syscalls.
- `deploy/ci/check-audit-lock.sh` -- pattern for a check that needs its own process.

## Tasks & Acceptance

**Execution:**
- [x] `internal/fsroot/path.go`, `fsroot.go`, tests -- path validation; open and hold the roots, refusing one that is, holds or sits inside the config directory once links are resolved; list one directory with entries typed folder, file, link or other. Attack corpus, symlink, FIFO, race and fuzz tests.
- [x] `internal/fsroot/landlock.go`, `landlock_syscall.go`, tests -- rule set, startup table and self-test over a small syscall interface with a fake; the raw calls and `unsafe` only in `landlock_syscall.go`.
- [x] `internal/authz/grants.go`, test -- whether any group may modify a folder.
- [x] `internal/web/{web,pages}.go`, new `listing.go`, tests -- the `/browse/{folder}/{path...}` route, sorting, links that keep the sort.
- [x] `web/web.go`, `web/templates/pages/folder.html`, `web/templates/base.html`, `web/static/{shelf.css,shelf.js}`, tests -- listing page; times as UTC text that a small static script turns into the viewer's local time.
- [x] `cmd/shelf/{main,run}.go`, `run_test.go` -- open the roots, then the audit log, then Landlock, then listen. Tests inject the restriction, because it cannot be undone in a process.
- [x] `.golangci.yml`, `deploy/ci/check-lint-gates.sh`, `deploy/ci/lint-fixtures/` -- allow `unsafe` and `*Syscall*` in `landlock_syscall.go` alone, never `Exec`, `ForkExec` or `StartProcess`; pin that file by SHA-256; fixtures prove a neighbouring file still fails.
- [x] `deploy/ci/check-landlock.sh`, `.github/workflows/ci.yml` -- on a kernel with Landlock, the release binary logs `landlock enforced`, lists a folder and writes its audit file, and a direct syscall outside the rule set is refused; without Landlock, one WARN. CI requires the enforced case and runs the fuzz test for a short, fixed time.
- [x] `deploy/ci/check-dev-stack.sh` -- alice's listing shows the sample files.
- [x] `docs/{routes,config,ci-gates,install}.md` -- routes, path rules, links, Landlock log lines, the 1,000-file timing step.

**Acceptance Criteria:**
- E01-REQ-24: WHEN the account opens a subfolder or goes up, Shelf shall keep the chosen sort in the address.
- E01-REQ-26: Shelf shall read a link's target only when the target is inside the same named folder.
- E01-REQ-27: Shelf shall apply Landlock after the roots and audit log are open and before it listens.
- INV-01: IF a folder's opened directory is, holds or sits inside the config directory, THEN Shelf shall refuse to start.
- E01-REQ-28 (OKR-5): WHEN the author lists a 1,000-file folder on their Unraid server, the request log shall show 2 s or less.

## Implementation Notes

- The opened-directory check is in `internal/fsroot/private.go`. It compares device and inode numbers, walking up from each side by descriptor, and holds both sides open meanwhile.
- `FuzzList` also makes a random link on each run, and checks each opened path against `filepath.EvalSymlinks`.
- Tests that need real folders behind the whole app handler are in `internal/fsroot/browse_test.go`, because lint lets no other package make files.
- The tree check pins `landlock_syscall.go` in every copy it scans, the stand-in module included, because lint's exclusion goes by path.
- Not run here: the enforced Landlock case (this server has no Landlock) and the Docker checks. CI runs them first.
- Still for the author: the 1,000-file timing and the sorting check on a phone (`docs/install.md`, step 7).

## Plan Change Log

## Review Triage Log

Pass 1, 2026-12-26: the quick lens (Q) and the security review the ticket asks for (S). The security review found no way for a request to reach anything outside its folder. 0 high, 3 medium, 8 low, 2 false.

| Finding | Verdict | Route | Evidence |
|---|---|---|---|
| Q1, S1b: a second mount of a directory below `/config` is not caught | low | patch | True: at a mount root `..` leads to the mount point's parent. The operator has to mount Shelf's own appdata as a folder. Docs corrected |
| Q2, S1a: nor is `/config` through another view of the disk, such as `/mnt/cache` | medium | patch | Device numbers differ, and the docs promised a refusal on the v1 target. Docs corrected, since the check cannot see it |
| Q3, S6: `net.Listen` reads `somaxconn` after the restriction | low | patch | Go falls back to a backlog of 128, which is plenty. Comment corrected |
| Q4, S6: `%2F` gives a directory a second address | low | patch | Validated after the decode, so still confined. Texts corrected, case tested |
| Q5: a fault on the state directory is reported as the config's | low | patch | `Open` used one message for both |
| Q6: the author's timing and phone checks, and the security review, have no result | false | reject | The first two follow the merge by design; the security review is recorded here |
| Q7: enforced Landlock has not run | false | reject | CI requires it before the merge (`check-landlock.sh --require`) |
| S2: a folder nested in another is readable through the outer one, whatever its own rules | medium | patch, defer | Reproduced by the reviewer. Documented now; whether to warn or refuse at start is the author's choice |
| S3: one entry that cannot be stat'ed makes the listing a 500 | low | reject | Needs a dead mount or bad inode inside a folder; the fix gives up the descriptor-relative stat |
| S4: no test fails if a link's target is checked, then read by path | medium | patch | Shown by mutation. Race on link targets added |
| S5: a symlinked config file's real directory is not protected | low | patch | Reproduced by the reviewer. Now compared too |
| S6: a listing has no time or entry limit | low | reject | Needs a hung mount or millions of entries. 1.9 sets bounds for the search |
| S note: no test names a single filebrowser advisory | low | reject | Every class has a test; the advisory suite is an E05 pre-ship gate |

## Design Notes

- **Links inside the folder** are followed and show their target's type, size and time. `os.Root` refuses every absolute link, even one that points back inside, so those show as plain links.
- **Names Shelf cannot address** (invalid UTF-8, or a backslash) are listed as text with no link, so nothing is hidden.
- **Name order** ignores case, then compares bytes. Folders have no size, so under a size sort they stay in name order.
- **Landlock rights** for a folder are read-write only if some group may modify it and `read_only` is off. A missing state directory gets no rule: Shelf already starts without it, but then needs a restart to use one made later.
- **The Landlock gate change** is the exception the ADR and `.golangci.yml` already announce for this story. The hash pin makes any later edit of that file visible.
- **Bind mounts:** the opened-root check also catches the config or state directory mounted at a second path. It cannot see a parent of it mounted elsewhere, such as all of appdata; `docs/install.md` says not to do that.

- **Errors:** a missing entry, a non-directory, a link loop, a name too long and an escape are "not found" (404). Any other errno (such as `EACCES` or `EIO`) is a 500, logged without the path. The escape error is recognised by holding no `syscall.Errno`.
- **One address per directory:** a trailing slash or an empty path after `/browse/{folder}/` is a bad path. Path rules are `fs.ValidPath` plus no NUL and no backslash; the web handler checks before calling the lister, and `fsroot` checks again.
- **Links:** stat them through the named root, never through a root on the subfolder, which would refuse links to elsewhere in the same folder. If that fails, show a plain link: not even the link's own size, which is its target's length.
- **Landlock tests:** the rule set binds the whole process for good, so no ordinary `go test` may apply it. A gated test, run alone by `check-landlock.sh`, does. `AllThreadsSyscall` needs `CGO_ENABLED=0`, so it fails under `-race`. Lint bans `os` calls in `cmd/shelf`, tests included.
- **Local runs:** untracked `.fuse_hidden*` files make `vcs.modified` true here. Leave them alone, never commit them, and make release builds from a clean clone under `/data`, deleted afterwards. `/tmp` is small and shared.

## Verification

**Commands:**
- `go vet ./... && go test ./... && go test -race ./...` -- expected: pass
- `go test -run '^$' -fuzz FuzzList -fuzztime 60s ./internal/fsroot` -- expected: no failure
- `golangci-lint run -c .golangci.yml ./...` and `deploy/ci/check-lint-gates.sh` -- expected: every check ok
- `deploy/ci/build-release.sh bin/shelf && deploy/ci/check-release-build.sh bin/shelf && deploy/ci/check-release-exclusion.sh bin/shelf && deploy/ci/check-audit-lock.sh bin/shelf && deploy/ci/check-landlock.sh bin/shelf` -- expected: every check ok. This server has no Landlock, so the enforced case first runs in CI
- `deploy/ci/check-dev-stack.sh --local` -- expected: every check ok

**Manual checks (if no CLI):**
- Security review of `fsroot` and the attack corpus against filebrowser's traversal and symlink advisories, before merge (ticket note).
- The author times a 1,000-file folder on the installed container, and tries each sort on a phone.
