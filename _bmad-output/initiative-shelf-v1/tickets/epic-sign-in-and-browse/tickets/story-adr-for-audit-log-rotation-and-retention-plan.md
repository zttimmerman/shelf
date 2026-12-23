---
title: 'ADR for audit log rotation and retention'
type: chore
ticket: '4'
created: '2026-12-23'
status: built
baseline_revision: '60789812f4c8e6cd8b1f3fb6a1e6bbfc7af389d3'
route: full
route_source: auto
risk: low
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
followup_review_recommended: true
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
warnings: []
deferred: []
---

<intent-contract>

## Intent

**Traces:** E01-REQ-05, INV-13, R2

**Problem:** Story 6 (1.6) cannot write sign-in audit entries in their final form until a decision record sets how the audit log under `/config` rotates, how long it is kept, how much disk it may use and how the operator copies it off the server.

**Approach:** Write one decision record in the format of the accepted records (`decision-record-toml-parser`). Compare the options. Choose a standard-library rotation that Shelf does itself, by size, with a fixed number of kept files. Show from a probe run that the live file stays append-only and that no entry is lost or written twice across rotation. Status stays Proposed until the author accepts.

## Boundaries & Constraints

**Always:** INV-13: one JSON line per audited event, with the INV-13 fields unchanged, in a file opened append-only. INV-15: no new dependency, so standard library only. INV-01: the audit files live under `/config` and are reached only through `internal/state`, never from a request-derived path. INV-14: nothing the record adds may put secrets in a log. Threat R2: the record names the off-box copy.

**Never:** no Go code, config keys or install notes in the repo; story 6 (1.6) builds the writer and its tests, story 5 (1.5) owns the config schema, story 7 (1.7) writes the install notes. No change to the audit entry fields or to `docs/security-invariants.md`. The probe lives in scratch under `/data` and is never committed. Never write "accepted" on the author's behalf: frontmatter `status: draft`, Status section "Proposed".

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-05 | Trigger reached | The next entry would push the live file past the size limit | The ADR's rule rotates before that write; the entry lands in the new live file | — |
| E01-REQ-05 | Entries during rotation | Many goroutines writing while rotation runs (probe) | Every entry appears exactly once across all files (probe output shown) | A lost or duplicate line rejects the design |
| INV-13 | Append-only | Live file after open and after rotation | Opened `O_WRONLY|O_APPEND`, never truncated; earlier bytes unchanged (probe shows fd flags) | — |
| E01-REQ-05 | Disk bound | Flood of entries | Total audit bytes never exceed the stated bound | An entry the bound cannot hold is refused |
| E01-REQ-05 | Rotation step fails | Rename, open or prune error | The entry is not written, the write returns an error, the audited action fails closed | Next write retries |
| R2 | Off-box copy | Operator wants a copy the Shelf user cannot edit | The ADR names the mechanism and what the install notes must say | — |

</intent-contract>

## Code Map

- `_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md` -- format to copy: frontmatter (`template: decision-record`, `version`, `status`, `created`, `updated`, `sources`), then Status, Context, Decision drivers, Options considered, Decision, Evidence, Consequences, Confirmation, Links.
- `docs/security-invariants.md` -- INV-13 (fields, append-only), INV-01 (`state` exception), INV-14, INV-15. No change.
- `_bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md` -- Audit and Logging conventions (audit in its own file under `/config` through `state`; slog JSON to stdout), Mounts table, deferred-decisions row "Audit log rotation and retention". No change.
- `_bmad-output/initiative-shelf-v1/threat-model.md` -- R2: append-only open; recommend shipping logs to journald or a remote sink. No change.
- `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md` -- story 6 consumes the rules (E01-REQ-21 append-only and rotation rows). Read only.

## Tasks & Acceptance

**Execution:**
- [x] `/data/shelf-scratch/1-4-auditprobe/` -- write a standard-library probe: one mutex-guarded writer on `os.Root`, size rotation with kept-file pruning, concurrent writers; report fd flags from `/proc/self/fdinfo`, per-file sizes, and a count of every entry ID across all files -- the ADR's evidence.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md` -- write the ADR: options, decision (trigger, retention, file names, disk bound), append-only argument, no-loss rule, failure rule, off-box copy, verbatim probe output, Confirmation tests for story 6, status Proposed.

**Acceptance Criteria:**
- E01-REQ-05: The ADR shall state the rotation trigger as a size in bytes.
- E01-REQ-05: The ADR shall state how many rotated files Shelf keeps.
- E01-REQ-05: The ADR shall state the open flags of the live file and that no code path truncates or rewrites it (INV-13).
- E01-REQ-05: The ADR shall state why an entry written during rotation lands in exactly one file, backed by probe output.
- E01-REQ-05: The ADR shall state the most bytes the audit files can use under `/config`.
- E01-REQ-05: The ADR shall state how the operator ships the log off the server (R2).
- The ADR shall show status Proposed; WHEN the author accepts, it shall show "Accepted by the author, <date>." with frontmatter `status: final`.

## Implementation Notes

- Probe: `/data/shelf-scratch/1-4-auditprobe/` (`writer.go`, `main.go`), not committed. `go vet .` clean; `go run .` exits 0 with every check PASS. Scenarios: trigger at exactly 10,485,760 bytes with production limits; torn last line at startup; 16 goroutines x 1,000 entries across 42 rotations (each ID once, stdout copy matches); flood with Keep=9 (bound never exceeded, oldest pruned first, oversize refused); fault injection at sync, rename, open, dirsync, prune and write (not written, error, retry writes once).
- `/proc/self/fdinfo` cannot show `O_TRUNC`: Linux clears it from the stored flags after `open`. The ADR says so and relies on the fixed open flags plus the unchanged-prefix check instead.
- fsync per entry on `shfs` ran at about 160 entries/s, so the flood estimate is about 36 minutes to roll over 100 MiB. Listed as an author question (coalescing refusals).
- Rotation code estimate raised from about 80 to about 300 lines, the size of the probe's writer.

## Plan Change Log

## Review Triage Log

### 2026-12-23 — Review pass
- verdicts: 12 findings — high 0, medium 3, low 8, false 0, maybe-false 0, plus 1 rejected
- findings:
  - `[medium]` `[patch]` Post-write `Sync` failure contradicted Confirmation/Evidence, was untested, and skipped the stdout copy — confirmed in probe (`inject("sync")` only in rotation; slog after Sync). Fixed: copy written right after `Write`; failed post-write sync returns an error tagged with the request ID plus a stdout error line; `presync`/`postsync` probe cases; Confirmation split.
  - `[low]` `[patch]` Startup order (last-byte check before rotate) would put a blank line into a fresh file. Fixed: numbered startup order, rotate before the torn-line check; probe changed to match.
  - `[low]` `[patch]` Bound "at every moment" false for an oversized file from a larger earlier limit; nothing past `audit-999999`. Fixed: bound states its exception; numbers are at least 6 digits with no upper limit; probe parser and scenario 6 cover it.
  - `[low]` `[patch]` Operator moving or deleting rotated files restarts numbering and reuses names, against the backup claim. Fixed: Files rule says the operator must not; install notes say so.
  - `[medium]` `[patch]` Single writer assumed, not enforced. Fixed: startup takes `flock(LOCK_EX|LOCK_NB)` on `/config/audit/lock` and refuses to start if held; in Confirmation; "Not shown" says the probe does not exercise it.
  - `[low]` `[patch]` fd flag decode `02502001` omitted `O_LARGEFILE` and `O_NOFOLLOW`. Fixed: decoder and ADR explain every bit; story 6 tests bits.
  - `[medium]` `[patch]` No rule for audit failures at startup. Fixed: any startup step failing means log the step and refuse to start (INV-11).
  - `[low]` `[patch]` Off-box example used `udp://` (silent loss, plaintext). Fixed: `tcp+tls://<host>:6514`, with a UDP warning.
  - `[low]` `[patch]` A refusal flood also slows every legitimate sign-in (one mutex, fsync per entry). Fixed: added to the flood bullet, Consequences and question 5.
  - `[low]` `[patch]` The `/proc` flag test needs `os.ReadFile`, flagged by `forbidigo` outside `internal/state`. Fixed: Confirmation places it in `internal/state`'s tests.
  - `[low]` `[patch]` Threat model lists R2's check as "Docs + config test"; ADR named no config test. Fixed: Links says v1 has no audit config key, so the check is story 7's install notes plus story 6's audit tests.
  - `[low]` `[reject]` Plan Design Notes still say "about 80 lines" — a plan-file note that names no defect in the ADR (the ADR and Implementation Notes say about 300).

## Design Notes

- Recommended rules (the ADR states each; the author decides the numbers):
  - Files in `/config/audit/` (dir `0700`, files `0600`). Live file `audit.jsonl`; rotated files `audit-NNNNNN.jsonl`, `NNNNNN` = 1 + the highest existing number, zero-padded to 6 digits. Ordering and pruning go by that number, never by clock or mtime.
  - Trigger: before a write, if the live file is non-empty and its size plus the entry would exceed 10 MiB (10,485,760 bytes), rotate first. No time trigger.
  - Retention: keep the newest 9 rotated files. An entry over 64 KiB is refused. Bound: 10 files x 10 MiB = 100 MiB (104,857,600 bytes). Estimate how long that lasts from a realistic sample entry (~300 bytes), and how fast a flood of refused identities rolls it over.
  - Rotation, all under the single writer's mutex: `Sync` the live fd; rename `audit.jsonl` to the next `audit-NNNNNN.jsonl` (target must not exist); open a new `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE|O_EXCL`, `0600`; close the old fd; sync the directory; prune rotated files beyond 9 (oldest number first); then write the entry and `Sync`. Each entry is one `Write` of the whole line on one fd while the mutex is held, so it lands in exactly one inode; rename moves no bytes.
  - At startup: open `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE`, `0600`; rotate first if already at the limit; prune; if the file is non-empty and its last byte (read through a separate read-only open) is not `\n`, the first write starts with `\n`. After a failed or short write, the next write also starts with `\n`.
  - Failure rule: if a write, rotation step or prune fails, or more than 9 rotated files exist, the entry is not written, the call returns an error, the audited action fails with a generic error (fail closed, as INV-11), and the error goes to the stdout log. The next write retries.
  - Shelf never truncates, seeks or rewrites an audit file and never opens one for reading except the last-byte check; deleting the oldest rotated file is the only removal, logged to stdout with its name.
  - Off-box (R2): each audit entry is also written as one slog JSON line to stdout (`msg` `audit`, same fields). Docker stores it in a root-owned file outside the container, which the Shelf user cannot edit. The install notes (1.7) tell the operator to ship container logs off box with Docker's `syslog` log driver (Unraid template Extra Parameters) or another remote sink, and to include `/config/audit/` in backups (rotated files never change, so incremental copies are cheap). Shelf itself makes no outbound connection. Be honest that append-only does not stop a compromised Shelf process (same uid) from deleting or rewriting its own files; the stdout copy and the off-box sink are the real R2 control. `chattr +a` is not an option: it needs `CAP_LINUX_IMMUTABLE` and would also block the rename.
  - Confirmation tests for story 6: fd flags via `/proc/self/fdinfo` (`O_APPEND` set, `O_RDWR`/`O_TRUNC` not); rotation at the byte limit; concurrent writers across many rotations with each entry ID counted exactly once; prune keeps 9; bound never exceeded; failure injection fails closed; the stdout copy matches each entry.
  - Author questions to list in the ADR and report: the size limit and file count; fail-closed when audit cannot be written; the stdout copy; which off-box route the author will run; whether to coalesce refused-identity entries under a flood (E01-REQ-21 now says one entry per refusal).
- Rotation inside Shelf, not by an outside tool: `copytruncate` truncates the live file (breaks INV-13), and Unraid has no logrotate for appdata. A library such as lumberjack is a dependency (INV-15) for about 80 lines of standard-library code.
- Rotated files get new names that never change afterwards, so incremental backups copy each once.
- Copy to stdout as the off-box route: Docker's log file is owned by root outside the container, so the Shelf user cannot edit a line once written. Any outbound shipping (syslog driver) is the operator's Docker setting, not Shelf code.

## Verification

**Commands:**
- `cd /data/shelf-scratch/1-4-auditprobe && go vet . && go run .` -- expected: exit 0; every entry counted once; live fd flags include `O_APPEND` and not `O_TRUNC`/`O_RDWR`; total bytes within the bound.
- `grep -n 'status:' _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md` -- expected: `status: draft`.

**Manual checks (if no CLI):**
- Each acceptance criterion maps to a section of the ADR.

## Auto Run Result

Status: built

- **Summary:** proposed decision record for audit log rotation and retention (E01-REQ-05, INV-13, R2): Shelf rotates `/config/audit/audit.jsonl` itself by size (10 MiB), keeps 9 numbered rotated files (bound 100 MiB), opens the live file `O_WRONLY|O_APPEND` only, fails closed when it cannot audit, takes a startup `flock`, and copies each entry to stdout for off-box shipping. Status stays Proposed (`status: draft`) for the author.
- **Files changed:**
  - `_bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md` -- the new ADR, with verbatim probe evidence and 5 author questions.
  - `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-adr-for-audit-log-rotation-and-retention-plan.md` -- this plan.
- **Review:** quick lens, 12 findings: 11 patched (3 medium, 8 low), 0 deferred, 1 rejected (stale line count in this plan's Design Notes; names no ADR defect).
- **Follow-up review recommended:** true. Three medium entries were patched, and two of the fixes are new rules added after review (the startup `flock` single-writer lock, which the probe does not exercise, and the post-write-sync rule). A second read of those two sections is worthwhile.
- **Verification:** `cd /data/shelf-scratch/1-4-auditprobe && go vet . && go run .` -- exit 0, `RESULT: PASS`, re-run by the orchestrating run after the patches. `grep status:` on the ADR -- `status: draft`. Manual check: each acceptance criterion maps to an ADR section (Numbers, Append-only, Why an entry lands in exactly one file, Off-box copy, Status).
- **Residual risks:** the probe (scratch only, not committed) does not exercise the startup lock or a real short write; the author must answer the ADR's 5 questions and accept it before story 6 builds to it.

