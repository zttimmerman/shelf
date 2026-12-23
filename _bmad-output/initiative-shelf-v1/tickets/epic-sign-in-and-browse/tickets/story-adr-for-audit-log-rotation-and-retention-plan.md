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
deferred:
  - summary: >-
      The threat model's R2 row still lists the control as shipping logs to journald or a remote sink, checked by docs plus a config test. The ADR now names Appdata Backup of /config plus the stdout copy, checked by story 7's install notes and story 6's audit tests.
    evidence: |-
      threat-model.md line 143 is unchanged. The plan's Boundaries forbid editing the threat model in this story. Update the row when the author accepts the ADR.
    location: >-
      _bmad-output/initiative-shelf-v1/threat-model.md:143
    severity: low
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

### 2026-12-23 — Author answers supersede the fail-closed design
- Trigger: the author answered the ADR's questions. Q1 keep 10 MiB / 9 files. Q2 fail open for v1. Q3 stdout copy yes. Q4 off-box copy is the existing Unraid Appdata Backup of `/config`, and syslog over tcp+tls is optional. Q5 keep one entry per refusal.
- Amended (outside the intent contract): the Design Notes failure and startup rules now follow fail open. The I/O matrix row "Rotation step fails" in the intent contract still says "fails closed". The author's answer supersedes it. The contract is left as written because it is read-only.
- Known-bad state avoided: a plan that contradicts the committed ADR.
- KEEP: size trigger, numbered immutable rotated files, append-only flags, single-mutex no-loss argument, the startup lock, verbatim probe evidence.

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

### 2026-12-23 — Review pass (fresh, after the author's answers; diff against main)
- verdicts: 11 findings — high 0, medium 3, low 8, false 0, maybe-false 0
- findings:
  - `[medium]` `[patch]` After a startup failure file auditing stayed off for the whole run, and the ADR called stdout-only "not a change" to INV-13. Fixed: while file auditing is off, each entry retries setup, and a stdout line marks when it is back on (probe scenario 7 shows recovery). "How this meets INV-13" now says the stdout-only case is a reading of INV-13 that the author must accept or amend (Author answers item 6, open).
  - `[medium]` `[patch]` The stdout copy has no stated retention, and Docker/Unraid rotation or `mode=non-blocking` can drop it silently. Fixed: stated as an accepted risk; the 1.7 install notes must name Unraid's Docker log size and file-count settings and warn against non-blocking.
  - `[medium]` `[patch]` Audit stdout lines up to 64 KiB could interleave with ordinary log lines (larger than PIPE_BUF). Fixed: one shared slog JSON handler for all stdout output; the probe uses one handler; a Confirmation test added.
  - `[low]` `[patch]` The pending leading newline was not counted, and runtime rotation could leave a blank line. Fixed: the trigger counts it, rotation clears it at runtime too; probe scenario 2 shows it.
  - `[low]` `[patch]` The syslog tcp/tcp+tls driver fails container start when the host is down, and the TLS options were missing. Fixed: noted for 1.7, with `syslog-tls-ca-cert`, client cert/key, and the non-blocking trade-off.
  - `[low]` `[patch]` lumberjack's defaults were described wrongly. Fixed: `MaxAge`/`MaxBackups` 0 keep every file.
  - `[low]` `[patch]` The plan still described the superseded fail-closed design. Fixed: Plan Change Log entry, Design Notes and Auto Run Result updated. The intent contract's matrix row is read-only and is noted as superseded.
  - `[low]` `[defer]` The threat model's R2 row was not updated to the new control and check. Deferred (frontmatter `deferred`): the plan forbids threat-model edits here; update it on acceptance.
  - `[low]` `[patch]` The backups were overstated as tamper-proof. Fixed: only an earlier backup outside the Shelf user's reach protects; the plugin's retention and the session drop on container stop are noted for 1.7.
  - `[low]` `[patch]` The lock state after a later startup failure was undefined. Fixed: once taken, the lock is held until exit; Confirmation covers it.
  - `[low]` `[patch]` The retry's open flags were unstated, so `O_EXCL` could fail forever on a stray file. Fixed: only the first attempt after a rename uses `O_EXCL`; every retry uses `O_WRONLY|O_APPEND|O_CREATE`; probe scenario 5 shows a stray file appended to.

## Design Notes

- Recommended rules (the ADR states each; the author decides the numbers):
  - Files in `/config/audit/` (dir `0700`, files `0600`). Live file `audit.jsonl`; rotated files `audit-NNNNNN.jsonl`, `NNNNNN` = 1 + the highest existing number, zero-padded to 6 digits. Ordering and pruning go by that number, never by clock or mtime.
  - Trigger: before a write, if the live file is non-empty and its size plus the entry would exceed 10 MiB (10,485,760 bytes), rotate first. No time trigger.
  - Retention: keep the newest 9 rotated files. An entry over 64 KiB is refused. Bound: 10 files x 10 MiB = 100 MiB (104,857,600 bytes). Estimate how long that lasts from a realistic sample entry (~300 bytes), and how fast a flood of refused identities rolls it over.
  - Rotation, all under the single writer's mutex: `Sync` the live fd; rename `audit.jsonl` to the next `audit-NNNNNN.jsonl` (target must not exist); open a new `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE|O_EXCL`, `0600`; close the old fd; sync the directory; prune rotated files beyond 9 (oldest number first); then write the entry and `Sync`. Each entry is one `Write` of the whole line on one fd while the mutex is held, so it lands in exactly one inode; rename moves no bytes.
  - At startup: open `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE`, `0600`; rotate first if already at the limit; prune; if the file is non-empty and its last byte (read through a separate read-only open) is not `\n`, the first write starts with `\n`. After a failed or short write, the next write also starts with `\n`.
  - Failure rule (superseded 2026-12-23 by the author's Q2 answer, fail open): if a file step fails, the action goes ahead. The entry still goes to stdout, a stdout error line names the step and the request ID, and the next entry retries the failed setup. The action fails only if neither copy can be written. Fail closed is a future option before E04.
  - Shelf never truncates, seeks or rewrites an audit file and never opens one for reading except the last-byte check; deleting the oldest rotated file is the only removal, logged to stdout with its name.
  - Off-box (R2): each audit entry is also written as one slog JSON line to stdout (`msg` `audit`, same fields). Docker stores it in a root-owned file outside the container, which the Shelf user cannot edit. The install notes (1.7) tell the operator to ship container logs off box with Docker's `syslog` log driver (Unraid template Extra Parameters) or another remote sink, and to include `/config/audit/` in backups (rotated files never change, so incremental copies are cheap). Shelf itself makes no outbound connection. Be honest that append-only does not stop a compromised Shelf process (same uid) from deleting or rewriting its own files; the stdout copy and the off-box sink are the real R2 control. `chattr +a` is not an option: it needs `CAP_LINUX_IMMUTABLE` and would also block the rename.
  - Confirmation tests for story 6: fd flags via `/proc/self/fdinfo` (`O_APPEND` set, `O_RDWR`/`O_TRUNC` not); rotation at the byte limit; concurrent writers across many rotations with each entry ID counted exactly once; prune keeps 9; bound never exceeded; failure injection fails open with a stdout copy (both copies failing fails the action); the stdout copy matches each entry.
  - Author questions to list in the ADR and report: the size limit and file count; fail-closed when audit cannot be written; the stdout copy; which off-box route the author will run; whether to coalesce refused-identity entries under a flood (E01-REQ-21 now says one entry per refusal).
- Rotation inside Shelf, not by an outside tool: `copytruncate` truncates the live file (breaks INV-13), and Unraid has no logrotate for appdata. A library such as lumberjack is a dependency (INV-15) for about 300 lines of standard-library code.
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

- **Summary:** proposed decision record for audit log rotation and retention (E01-REQ-05, INV-13, R2): Shelf rotates `/config/audit/audit.jsonl` itself by size (10 MiB), keeps 9 numbered rotated files (bound 100 MiB), opens the live file `O_WRONLY|O_APPEND` only, fails open when the file side fails (per the author's answer), always copies each entry to stdout, and takes a startup `flock`. The off-box copy is the author's Appdata Backup of `/config`. Status stays Proposed (`status: draft`) for the author.
- **Files changed:**
  - `_bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md` -- the new ADR, with verbatim probe evidence and 5 author questions.
  - `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-adr-for-audit-log-rotation-and-retention-plan.md` -- this plan.
- **Review:** pass 1 (quick lens), 12 findings: 11 patched (3 medium, 8 low), 1 rejected (a stale line count in this plan; since fixed anyway). Author answers applied 2026-12-23. Pass 2 (fresh quick lens on the whole diff against main), 11 findings: 10 patched (3 medium, 7 low), 1 deferred (the threat model's R2 row).
- **Follow-up review recommended:** true (after pass 2: three medium patches, including the fail-open retry and the INV-13 reading). Three medium entries were patched, and two of the fixes are new rules added after review (the startup `flock` single-writer lock, which the probe does not exercise, and the post-write-sync rule). A second read of those two sections is worthwhile.
- **Verification:** `cd /data/shelf-scratch/1-4-auditprobe && go vet . && go run .` -- exit 0, `RESULT: PASS`, re-run by the orchestrating run after the patches. `grep status:` on the ADR -- `status: draft`. Manual check: each acceptance criterion maps to an ADR section (Numbers, Append-only, Why an entry lands in exactly one file, Off-box copy, Status).
- **Residual risks:** the author must accept the INV-13 reading for stdout-only entries, or amend INV-13 (ADR Author answers item 6); the probe (scratch only, not committed) does not exercise the startup lock or a real short write; the author must answer the ADR's 5 questions and accept it before story 6 builds to it.

