---
title: 'Shelf keeps a rotating audit log that survives failures'
type: feature
ticket: '12'
created: '2026-12-25'
status: built
baseline_revision: '9951bcb433e5738c65ec51e511a2c2ddcff7bc76'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-keeps-a-rotating-audit-log-that-survives-failures.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-21, E01-REQ-51, E01-REQ-52, E01-REQ-53; INV-01, INV-13, INV-14; threat R2

**Problem:** Shelf has no audit log, so story 1.6 cannot record sign-ins.

**Approach:** Build the audit rotation ADR's writer: `internal/state` owns the locked, append-only, size-rotated files; `internal/audit` writes each entry to the file and to stdout and tells the caller whether the action may proceed. Shelf opens it at startup. The entry format and file layout become a doc.

## Boundaries & Constraints

**Always:** INV-01 (audit files only in `internal/state`, through an `os.Root` on the audit folder, by fixed names or a name built from a number), INV-13 (file and stdout copies; append-only), INV-14 (an entry holds only the INV-13 fields). The ticket's requirements and verification table, and the ADR's Decision section, bind in full.

**Never:** sending an entry from a handler, or any session or identity code (1.6); the production image, `/config` layout and install notes (1.7); Landlock (1.8). No config key or flag. No change to the request log's fields, `.golangci.yml`, pins, or any existing gate's rule. No new dependency. No exported fault-injection hook.

## I/O & Edge-Case Matrix

The ticket's verification table binds in full; these rows add what it leaves open.

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-51 | State directory | `-config /config/shelf.toml`; `-config /x/a.toml` | `/config/state`; `/x/state`, next to the config file | — |
| E01-REQ-53 | State directory missing | No `state` directory | Not created (Landlock ADR: Shelf writes nothing directly in `/config`); file auditing off; Shelf starts | One error line, step `dir`; the next entry after it appears reaches the file |
| E01-REQ-21, INV-13 | Entry with no root or path | A sign-in | Both keys present and empty, in both copies | — |
| E01-REQ-52 | Partial write | Some bytes written, then an error | Size counts them; the next entry starts on its own line | One error line, step `write` |
| E01-REQ-51 | Odd names in the folder | `audit-0000001.jsonl`, `audit-12345.jsonl`, `audit-00001x.jsonl`; a directory named like a rotated file | Never deleted | — |
| E01-REQ-53 | Refused start | Bad config | Audit folder untouched | — |
| E01-REQ-53 | Shelf stops | SIGTERM | Lock released after both listeners have stopped | — |

</frozen-after-approval>

## Code Map

- `cmd/shelf/run.go` `run`, `main.go` -- wiring. `run` gets the state directory from `main` (`filepath.Dir` of `-config`, plus `state`). Open the writer after the route audits and before `listen`; close it after `wg.Wait()`.
- `cmd/shelf/run_test.go` -- `start` and every `run(...)` call need the new argument. `TestRefusesBadConfig` wants exactly one log line.
- `internal/reqlog/reqlog.go` `New` -- the one JSON handler, UTC times. Audit uses `log.Handler()`. Do not change it, or create a second handler.
- `internal/config/config.go` `exposed` -- already refuses a folder that holds or sits in the config directory, so it covers `state`.
- `/data/shelf-scratch/1-4-auditprobe/writer.go` -- the ADR's probe writer. Use it as a reference, not a copy.
- `.golangci.yml` -- `os.*` and `syscall.*` are allowed only in files directly in `internal/state`, tests included. `os/exec` and `syscall.ForkExec` are banned in tests too, so a Go test cannot start a second process. No build tags or `testdata/` Go files. `#nosec` needs a rule and a reason.
- `deploy/dev/shelf.Dockerfile`, `compose.yaml` -- the container is `read_only`, `/config` is root's, and Shelf is uid 65532: it needs a writable `/config/state`.
- `deploy/ci/check-release-exclusion.sh` X-6 runs Shelf with no state directory; it reads only the `shelf ready`, `cannot listen` and `config refused` lines, so it is unaffected.

## Tasks & Acceptance

**Execution:**
- [x] `internal/state/audit.go` -- the file side: `OpenAudit(stateDir, log)` never fails the start; `Append(line)` returns a typed error naming the step; `Close`. Limits and the fault hook are unexported fields.
- [x] `internal/audit/audit.go`, `audit_test.go` -- `Entry`, `Writer`; `Write` returns nil when the action may proceed and an error when it must fail. Tests: fields, guard, stdout failing alone, concurrent large audit and ordinary lines.
- [x] `internal/state/export_test.go`, `audit_test.go` (package `state_test`) -- the rest of the ticket's table, driving the real `audit.Writer` over real files, with a fault at each step.
- [x] `cmd/shelf/main.go`, `run.go`, `run_test.go` -- wiring; tests for a fresh start, a missing state directory, a refused start, and a second Shelf on the same directory.
- [x] `deploy/ci/check-audit-lock.sh`, a step in the `release` job of `.github/workflows/ci.yml`, `docs/ci-gates.md` -- the two-process check: two release binaries on one state directory; then the state test with `flock(1)` holding the lock until told to let go.
- [x] `deploy/dev/shelf.Dockerfile`, `compose.yaml`, `deploy/ci/check-dev-stack.sh`, `docs/dev-stack.md` -- a named volume at `/config/state` owned by Shelf's uid; the check fails if Shelf logs an `ERROR` line or the live audit file is missing.
- [x] `docs/audit.md`, `docs/config.md` -- the entry format and file layout contract: fields, names, limits, steps, how to read torn or blank lines; where the state directory is and that the operator creates it.

**Acceptance Criteria:**
- E01-REQ-53: WHEN two release-built Shelf processes share a state directory, the second shall log one `lock` error, start, and leave the audit folder unchanged.
- INV-01 (R2): the only delete call in `internal/state` shall take a name built from a number, through the audit `os.Root`, checked by a separate review of the prune code.
- INV-15: WHEN the change is pushed, every existing CI gate shall pass with no gate rule changed.

## Implementation Notes

- `ts` has a fixed width (six decimals), so entries sort as text and tests can hit byte limits exactly.
- `ready` also retries a failed sync after a write (`postsync`) before the next entry, as E01-REQ-52 Retry says; the Design Notes' step order does not list it. While that sync keeps failing, entries go to stdout only.
- `TestLockHeldByAnotherProcess` is skipped in a plain `go test`; `check-audit-lock.sh` runs it and fails if it was skipped.
- The dev stack's Docker mode has not run yet: no Docker on the build machine.

## Plan Change Log

## Review Triage Log

Pass 1 (quick lens, plus the separate prune review the INV-01 criterion asks for), 2026-12-25. Verdicts: high 0, medium 3, low 3, false 1, maybe-false 2.

| # | Finding | Verdict | Route | Evidence / action |
|---|---|---|---|---|
| 1 | Quick: after a failed `lock` step, a deleted and recreated audit folder is never opened again | medium | patch | `a.dir` stayed set, against `docs/config.md` and E01-REQ-53 Recovery. Now dropped on a failed lock; `TestFolderReplaced` |
| 2 | Quick and prune review: a live file moved or deleted while Shelf runs makes every entry after the next rotation fail at `rename` until a restart | medium | patch | Confirmed by experiment. `rename` now drops the live file on `ErrNotExist`; `TestLiveFileDeleted`. The gap before that rotation is documented |
| 3 | Quick: the `lock` row in `docs/audit.md` names one of two causes | medium | patch | It is the contract an operator reads. Both causes named |
| 4 | Quick: the separate prune review is not recorded | false | reject | It ran beside this lens. Result: one delete call, its name built from a number only, through the audit `os.Root`, only under the lock; it cannot reach the newest 9, the live file or the lock file by name |
| 5 | Prune review: a planted symlink named `audit.jsonl` or `lock` that points at a rotated file is followed | low | reject | Confirmed, but planting it takes write access to the 0700 folder, which already allows deleting the files. The fix adds guards |
| 6 | Prune review: deleting `lock` while Shelf runs lets a second Shelf take a new one | low | reject | Inherent to `flock`. `docs/audit.md` says not to delete it |
| 7 | Prune review: no `RENAME_NOREPLACE` between the check and the rename | low | reject | Needs a writer that ignores the lock; the ADR sets check-then-rename under the lock |
| 8 | Prune review: a name listed twice by one directory read could prune the 9th newest | maybe-false | reject | No way to reach it is known. Would be low |
| 9 | Prune review: two containers that reach one folder through `/mnt/user` and `/mnt/cache` might both get the lock | maybe-false | reject | Untested; settled by a `flock` through both paths. Needs two Shelfs on one appdata folder by different paths. Would be low |

## Design Notes

- **One `ready` routine** runs at startup and before every write, and does whatever is still due, in the ADR's order: folder, lock, open, directory sync, rotate, last byte, prune. Each step clears its own flag on success, so "retry the failed step" and "recover from a failed startup" are the same code. A failed pre-rename sync or rename stays due, even if the next entry would fit.
- **After a failed write** the next line always starts with `\n` unless the file is empty, as the ADR says. This can leave a blank line, so `docs/audit.md` tells readers to skip lines that do not parse.
- **Rotated names must round-trip:** a name counts only if formatting its number gives the same name, so a prune can never build a name that was not listed. Prune regular files only, because `Remove` also deletes empty directories.
- **Why the combined tests live in `internal/state`:** lint allows file calls only there, and an external test package can import `internal/audit` and still reach the unexported hook through `export_test.go`.
- **Step names** in error lines: `dir`, `lock`, `open`, `lastbyte`, `presync`, `rename`, `dirsync`, `prune`, `size`, `write`, `postsync`.

## Verification

**Commands:**
- `CGO_ENABLED=0 GOFLAGS=-mod=readonly go vet ./... && go test ./...` -- pass
- `CGO_ENABLED=1 go test -race ./internal/... ./cmd/...` -- pass
- `~/go/bin/golangci-lint run -c .golangci.yml ./...` -- 0 issues
- `PATH=$PATH:~/go/bin deploy/ci/check-lint-gates.sh` -- every line `ok`
- `deploy/ci/build-release.sh bin/shelf && deploy/ci/check-release-build.sh bin/shelf && deploy/ci/check-release-exclusion.sh bin/shelf` -- pass on a clean tree
- `deploy/ci/check-audit-lock.sh bin/shelf` -- every line `ok`
- `deploy/ci/check-dev-stack.sh --local` -- every line `ok`; the Docker mode runs only in CI

**Manual checks:**
- Run the state tests once with `TMPDIR` on `/data` (`shfs`), the filesystem Unraid's appdata uses.
