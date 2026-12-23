---
id: 12
type: story
title: "Shelf keeps a rotating audit log that survives failures"
parent: epic-sign-in-and-browse
covers: [E01-REQ-21, E01-REQ-51, E01-REQ-52, E01-REQ-53]
okrs: []
invariants: [INV-01, INV-13, INV-14]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [4, 5]
refined: true
hitl: false
risk: high
---

# Shelf keeps a rotating audit log that survives failures

## Description

`internal/audit` and `internal/state` write each audit entry to a size-rotated, append-only file in Shelf's state directory and to stdout, failing open as the audit rotation ADR sets. It writes the audit entry format and file layout as a doc; story 6 sends the first entries.

## Requirements

- **E01-REQ-21 — Two copies:** WHEN Shelf writes an audit entry, Shelf shall write it to the live audit file and as one `msg` `audit` stdout line (INV-13).
- **E01-REQ-21 — Append-only:** Shelf shall open the live audit file only as `O_WRONLY|O_APPEND|O_CREATE`, adding `O_EXCL` only on the first open after a rotation.
- **E01-REQ-21 — No rewrite:** Shelf shall never truncate, seek in, rewrite or rename a rotated audit file.
- **E01-REQ-51 — Audit folder:** Shelf shall keep its audit files in `<state dir>/audit/`, mode 0700, inside Shelf's state directory.
- **E01-REQ-51 — Audit files:** Shelf shall name the live file `audit.jsonl` and rotated files `audit-NNNNNN.jsonl`, each mode 0600.
- **E01-REQ-51 — Through state:** Shelf shall reach every audit file through an `os.Root` on the audit directory, by fixed names only (INV-01).
- **E01-REQ-51 — Size trigger:** IF the live file is non-empty and the next line would take it past 10,485,760 bytes, THEN Shelf shall rotate before writing.
- **E01-REQ-51 — Numbering:** Shelf shall number each rotated file one above the highest number present, zero-padded to at least 6 digits.
- **E01-REQ-51 — Order by number:** Shelf shall order and prune rotated files by their number, never by clock or modification time.
- **E01-REQ-51 — Retention:** WHEN Shelf rotates, Shelf shall delete rotated files beyond the newest 9, lowest number first.
- **E01-REQ-51 — Prune logged:** WHEN Shelf deletes a rotated file, Shelf shall log the file's name to stdout.
- **E01-REQ-51 — Rotation steps:** Shelf shall rotate under the writer's one mutex in the audit ADR's order: sync, rename, exclusive open, directory sync, prune, write.
- **E01-REQ-51 — Entry limit:** IF an entry exceeds 65,536 bytes, THEN Shelf shall refuse it in the file and still write its stdout copy.
- **E01-REQ-51 — Torn line:** IF the live file does not end in `\n` at startup or after a failed write, THEN Shelf shall start the next line with `\n`.
- **E01-REQ-51 — Fresh file:** WHEN Shelf rotates, Shelf shall drop any pending leading `\n`, so a new live file never starts with a blank line.
- **E01-REQ-52 — Fail open:** IF an audit file step fails, THEN the audit writer shall report that the action may proceed.
- **E01-REQ-52 — Failure logged:** IF an audit file step fails, THEN the audit writer shall log a stdout error line with the request ID and step.
- **E01-REQ-52 — Retry:** WHEN the next entry arrives after a failed file step, Shelf shall retry that step before writing the entry.
- **E01-REQ-52 — No resend:** Shelf shall not write a failed entry to the file again after its stdout copy stands as the record.
- **E01-REQ-52 — Guard:** IF both the file write and the stdout copy fail, THEN the audit writer shall report that the action must fail.
- **E01-REQ-52 — Checked stdout:** Shelf shall write the stdout audit copy by calling the handler's `Handle` directly and keeping its error.
- **E01-REQ-52 — One stdout handler:** Shelf shall write every stdout line through one shared `slog` JSON handler, deriving others only through `WithAttrs` and `WithGroup`.
- **E01-REQ-53 — Startup lock:** WHEN Shelf starts, Shelf shall take an exclusive non-blocking `flock` on the audit lock file and hold it until exit.
- **E01-REQ-53 — Lock held elsewhere:** IF another process holds the audit lock, THEN Shelf shall open no audit file except the lock file.
- **E01-REQ-53 — Startup failure:** IF an audit startup step fails, THEN Shelf shall log one error line naming the step and start with file auditing off.
- **E01-REQ-53 — Recovery:** WHEN a retried audit setup succeeds, Shelf shall turn file auditing back on and log one stdout line saying so.

## Invariants & Boundaries

- Binding invariants: `INV-01` (audit files only through `state` on an `os.Root`), `INV-13` (as amended 2026-12-23: file and stdout copies, append-only), `INV-14` (entries carry only the INV-13 fields)
- Threat rows and their negative tests here: R2 (append-only, no rewrite, stdout copy outside the Shelf user's reach).
- Contract written here: the audit entry format and the audit file layout, as a doc under `docs/`.
- Must not add: any audit config key. Fail closed stays a future option (audit rotation ADR, Failure rule).
- Must not change: story 5's request log fields; every stdout line goes through the one shared handler.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E01-REQ-21 (R2) | Live fd's `/proc/self/fdinfo` flags at startup and after a rotation | `O_WRONLY` and `O_APPEND` bits set, `O_RDWR` clear; bits checked one by one | Test in `internal/state` |
| E01-REQ-21 | One entry | One file line and one stdout `msg` `audit` line with the same fields | Audit test |
| E01-REQ-51 | Live file exactly at the limit (a smaller test limit is allowed); then one more entry | No rotation; then rotation first, entry is the new file's first line | Audit test |
| E01-REQ-51 (R2) | Concurrent writers across many rotations; snapshot of the live file before a rotation | Every request ID exactly once; every line parses; snapshot is a prefix of the rotated file | Audit test |
| E01-REQ-51 | Many rotations | Exactly 9 rotated files, the newest numbers; total bytes never over 10 × the limit after any write | Audit test |
| E01-REQ-51 | Entry of 64 KiB; entry of 64 KiB + 1 | Written; refused by the file, stdout copy and error line written, writer reports the action may proceed | Audit test |
| E01-REQ-51 | Startup on a file ending mid-line; a torn file whose size, pending `\n` and entry cross the limit | Next entry on its own line; rotates first, fresh file starts with the entry | Audit test |
| E01-REQ-51 | Directory holding `audit-999999.jsonl` | Next rotation is `audit-1000000.jsonl`; pruning still by number | Audit test |
| E01-REQ-52 | Injected failure at pre-rename sync, rename, open, directory sync, prune, write | No file line; one stdout copy; one error line with request ID and step; writer reports the action may proceed; next entry reaches the file | Fault-injection test per step |
| E01-REQ-52 | Injected failure of the sync after the write | Line in the file once; one stdout copy; one error line; writer reports the action may proceed | Fault-injection test |
| E01-REQ-52 | Failed post-rotation open, then a stray `audit.jsonl` appears | Retry appends to the stray file; never truncates it | Fault-injection test |
| E01-REQ-52 | Stdout writer fails alone; file and stdout both fail | Writer reports may proceed, with the file line; writer reports the action must fail | Fault-injection test |
| E01-REQ-52 | Concurrent large audit lines and ordinary log lines | Every stdout line parses as one JSON object | Concurrency test |
| E01-REQ-53 | Audit lock held by a second process; then released | File auditing off, one `lock` error line, nothing written in the audit directory, stdout copies written; next entry reaches the file with one "on again" line | Two-process test |
| E01-REQ-53 | Injected failure of each startup step (lock, open, last-byte read, rotation, prune); unwritable audit directory | Starts with file auditing off, one error line naming the step; next entry after the fix reaches the file; lock stays held | Startup test |
| E01-REQ-51 | Fresh start | `<state dir>/audit/` at mode 0700; `audit.jsonl` and the lock file at 0600 | Startup test |

Verify: run the audit test suite; start two Shelf processes on one state directory and see the second log one `lock` error and write nothing in the audit folder; write past a small test limit and see rotation with the newest 9 rotated files kept.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Consistency conventions (Audit)
- decision — _bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md, sections Decision, Failure rule and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md, section Rule set (Shelf's state directory)
- security — docs/security-invariants.md, INV-01, INV-13, INV-14
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Repudiation (R2)

## Notes

- High risk: one check beyond the criteria — a review of the prune code, which deletes files: it builds names from a number only, through the `os.Root`.
- Decision: 2026-12-23 — split from the old story 6 at the author's request; built before story 6.
- Decision: 2026-12-23 — the author moved the audit folder into Shelf's state directory (`<state dir>/audit/`, for example `/config/state/audit/`), so Shelf has one writable area and needs no extra Landlock rule; the audit rotation ADR carries the dated path amendment. Story 7 fixes the state directory's name (E01-REQ-55); until then this story uses `/config/state`.
- Tests must cover the startup `flock` across two processes and large concurrent stdout lines (audit rotation ADR, Evidence: Not shown).
