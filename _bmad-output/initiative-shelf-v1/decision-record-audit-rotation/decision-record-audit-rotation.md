---
title: "ADR: Shelf rotates its audit log by size and keeps 9 rotated files"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-23"
updated: "2026-12-23"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ../tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md
---

# ADR: Shelf rotates its audit log by size and keeps 9 rotated files

## Status

Accepted by the author, 2026-12-23. It answers the "Audit log rotation and retention" row of the architecture's deferred decisions and covers E01-REQ-05. Story 6 builds the writer to these rules and tests them. The author's answers are in [Author answers](#author-answers-2026-12-23). This record amends INV-13 so the stdout copy counts while the file cannot be written.

Path amended by the author, 2026-12-23: the audit folder is `<state dir>/audit/` (for example `/config/state/audit/`), per the [Landlock record](../decision-record-landlock/decision-record-landlock.md), so Shelf has one writable area under `/config` and needs no extra Landlock rule. The path mentions below follow it.

## Context

- [INV-13](../../../docs/security-invariants.md#inv-13--everything-that-changes-state-is-audited) requires one JSON line per audited event (timestamp, request ID, `sub`, source IP, action, root, path, result) in a file opened append-only. This record does not change the fields. It amends the invariant's text so that, while the file cannot be written, the stdout copy is the event's line (see [How this meets INV-13](#how-this-meets-inv-13)).
- The [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#consistency-conventions) puts the audit log in its own file under `/config`, written through `state`. `state` is the [INV-01](../../../docs/security-invariants.md#inv-01--all-filesystem-access-goes-through-internalfsroot) exception for Shelf's own files and never receives a request-derived path. Ordinary logs are `log/slog` JSON on stdout.
- Without rotation the file grows until `/config` fills. On Unraid, `/config` is usually the appdata share, which other containers use too.
- Threat R2 in the [threat model](../threat-model.md) is audit log tampering by the app user. Its planned control is the append-only open, plus a recommendation to ship logs to journald or a remote sink.
- [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified) makes every new dependency cost an ADR and one of 10 slots.
- Story 6 writes the first audit entries: one per session created and one per refused identity (E01-REQ-21). E04 adds downloads and changes later.

## Decision drivers

1. The live file is only ever opened append-only and is never truncated or rewritten (INV-13).
2. Each entry lands in exactly one file, once, even while rotation runs and other requests are writing.
3. A hard bound on the bytes the audit files can use under `/config`.
4. No new dependency and no outside tool (INV-15, INV-02).
5. A copy the Shelf process cannot edit after the fact (R2).
6. No audited event goes unrecorded: every event writes at least one copy of its entry, or the action fails. In v1 a failure of the file alone does not block the action (fail open, see [Failure rule](#failure-rule)).

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Shelf rotates by size, keeping a fixed number of numbered files, in about 300 lines of standard library (the size of the probe's writer)** | One process owns every byte, so rotation and writes share a mutex. Rename moves no bytes, so nothing is lost or copied twice. Hard disk bound. No dependency | Shelf owns the code and its tests |
| B. An outside `logrotate` with `copytruncate` | No rotation code in Shelf | `copytruncate` truncates the live file, which breaks INV-13, and loses lines written between the copy and the truncate. Unraid has no logrotate for appdata, so the operator would have to set it up |
| C. An outside `logrotate` with rename and a signal to reopen | No truncation | Unraid has no logrotate for appdata. Shelf must handle a signal to reopen; lines written between the rename and the reopen go to the renamed file, so the bound depends on the outside tool |
| D. A library such as `gopkg.in/natefinch/lumberjack.v2` | Known code | A dependency (INV-15) for what option A does in about 300 lines. Its defaults (`MaxAge: 0`, `MaxBackups: 0`) keep every old file; it prunes by age or count only when configured. Its backup file names carry a timestamp, so ordering follows the clock |
| E. Rotation by time (daily) | Files map to days | Gives no disk bound: a flood in one day fills `/config`. Adds a clock dependency to ordering |
| F. No rotation | Simplest | No disk bound; the file grows until `/config` fills |

## Decision

We will use **option A**: Shelf rotates the audit log itself, by size only, and keeps a fixed number of rotated files. No time trigger.

### Files

- Directory `<state dir>/audit/`, mode `0700`, created by `state`. Files are mode `0600`.
- The live file is `audit.jsonl`.
- Rotated files are `audit-NNNNNN.jsonl`, where `NNNNNN` is 1 plus the highest number already in the directory, zero-padded to at least 6 digits (`audit-000001.jsonl`, `audit-000002.jsonl`, …). Six digits is a minimum width, not a limit: after `audit-999999.jsonl` comes `audit-1000000.jsonl`, and the parser accepts any number of digits from 6 up. Order and pruning go by that number, never by the clock or mtime. A rotated file never changes after its rename.
- The operator must not move or delete rotated files; Shelf prunes them. If the operator does, numbering restarts from the highest number left (from 1 if none is left), and names a backup already holds come round again. The install notes (story 7) say so.
- A lock file, `<state dir>/audit/lock`, holds an exclusive lock while Shelf runs (see [Startup](#startup)).
- `state` opens `<state dir>/audit/` as an `os.Root` and reaches every audit file through it, by these fixed names only.

### Numbers

| Rule | Value |
|---|---|
| Rotation trigger | Before a write, if the live file is non-empty and its size plus the line would exceed **10,485,760 bytes** (10 MiB), rotate first. The line includes a pending leading `\n` (see [Startup](#startup)), so the live file never passes the limit |
| Retention | The newest **9** rotated files |
| Largest entry | **65,536 bytes** (64 KiB), its own newline included; a pending leading `\n` adds at most one byte, which the trigger counts. The file refuses a larger entry; like any file failure, it still goes to stdout (see [Failure rule](#failure-rule)) |
| Disk bound | 10 files × 10,485,760 = **104,857,600 bytes** (100 MiB): the live file plus 9 rotated files, each at most 10 MiB |

The bound holds at every moment, not only between writes, with one exception: a live file left larger than 10 MiB by an earlier, larger setting is rotated at startup as it is, and counts against the disk until it is pruned 9 rotations later. Apart from that, during a rotation there are briefly 10 rotated files and an empty live file, which is still at most 10 × 10 MiB. The prune then runs before the entry is written.

How long that lasts, from a sign-in entry of about 300 bytes (100 MiB holds about 349,000 of them):

- **Normal use.** One user, sessions of at most 12 hours (AD-5), and a session made again after each restart. Even at 200 entries a day, which E04's downloads and changes might reach, the files hold about 4.8 years of history.
- **A flood of refused identities.** Each refusal writes one entry (E01-REQ-21), and each entry is fsynced. The probe below wrote about 160 entries a second on the same kind of Unraid user share that holds appdata. At that rate a flood rolls the whole 100 MiB over in about 36 minutes, and the oldest history is gone. Only a device on the tailnet can reach Shelf, through Tailscale Serve, so a flood needs a tailnet member. The stdout copy (below) still has every entry while Docker keeps it. A flood also slows everyone else: every audited action, legitimate sign-ins included, waits on the same mutex and an fsync per entry, so at about 160 entries a second a flood queues real sign-ins behind it. The author chose to keep one entry per refusal (E01-REQ-21 unchanged); the risk is listed under [Consequences](#consequences).

### Rotation steps

All under the writer's single mutex. The lock file (see [Startup](#startup)) makes this Shelf the only writer to the directory, so a second instance on the same appdata cannot overwrite a rotated file:

1. `Sync` the live file (the pre-rename sync).
2. Check that the next `audit-NNNNNN.jsonl` does not exist, then rename `audit.jsonl` to it. The old fd now names a rotated file; Shelf never writes to it again and closes it.
3. Open a new `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE|O_EXCL`, mode `0600`.
4. Sync the directory, so the rename and the new file survive a crash.
5. Prune: delete rotated files beyond 9, lowest number first. Each deletion is logged to stdout with the file name.
6. Write the entry to the new live file, then `Sync`.

### Append-only

- The live file is opened with one of two fixed flag sets: `O_WRONLY|O_APPEND|O_CREATE|O_EXCL` for the first attempt right after a rotation's rename, and `O_WRONLY|O_APPEND|O_CREATE` everywhere else: at startup and for every retry, including a retry after that first post-rotation attempt failed. A retry never uses `O_EXCL`, so a stray `audit.jsonl` that appeared meanwhile is appended to, never truncated, and cannot block the retry for ever. Never `O_RDWR`, never `O_TRUNC`. The kernel's stored flags also carry bits Shelf does not ask for: Go adds `O_CLOEXEC`, `os.Root` opens with `O_NOFOLLOW`, and 64-bit Linux sets `O_LARGEFILE`.
- No code path truncates, seeks, rewrites or renames a rotated file. The only removal is the prune of the oldest rotated file.
- Shelf reads an audit file once: at startup, the last byte of `audit.jsonl`, through a separate read-only open (see [Startup](#startup)).
- `/proc/self/fdinfo` shows `flags: 02502001` on the live fd in the probe: `O_WRONLY` (01), `O_APPEND` (02000), `O_LARGEFILE` (0100000), `O_NOFOLLOW` (0400000) and `O_CLOEXEC` (02000000). So story 6's flag test checks individual bits (`O_WRONLY` and `O_APPEND` set, `O_RDWR` clear), never the whole value. Linux clears `O_TRUNC` from the stored flags after `open`, so fdinfo cannot show its absence. The fixed flags above, and the probe's check that bytes written before a rotation are unchanged after it, cover that instead.

### Why an entry lands in exactly one file

- Each entry is one `Write` call of the whole line, on one fd, while the mutex is held. Rotation runs under the same mutex, so a write and a rotation never overlap.
- The fd that receives the write points at one inode. Rename changes the name of that inode and moves no bytes, so an entry written before the rename is in the rotated file, and one written after is in the new live file. No byte is copied, so none can be written twice.
- The rotation check runs before the write. So the entry that would cross the limit is the first line of the new live file, not split across two.
- The probe below ran 16 goroutines writing 16,000 entries across 42 rotations and found every request ID exactly once.

### Startup

In this order:

1. Open `<state dir>/audit/lock` (`O_WRONLY|O_CREATE`, mode `0600`) and take an exclusive, non-blocking `flock` on it (`syscall.Flock` with `LOCK_EX|LOCK_NB`, standard library). The lock is held until Shelf exits.
2. Open `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE`, mode `0600`, and read its size.
3. If the file is already at or over 10 MiB, rotate. The new live file is empty, so no newline is pending.
4. If the live file is non-empty, read its last byte through a separate read-only open. If that byte is not `\n` (a crash mid-write), the first write starts with `\n`, so the torn line stays one unparsable line and the next entry starts on its own line.
5. Prune.

After a failed or short write, the next write also starts with `\n`. A rotation clears a pending newline, at startup or at runtime: the newline belonged to the file that was renamed, so a fresh live file never starts with a blank line.

If any startup step fails (the lock, including a lock another process holds; the open; the last-byte read; the rotation; or the prune), Shelf logs a loud error to stdout, one line naming the step and why, and starts anyway with file auditing off. Stdout auditing stays on, so every entry still has its stdout copy.

While file auditing is off, each entry first retries the setup that failed: take the lock if it is not held, then open `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE`, rotate if at the limit, check the last byte and prune, as at startup. If the retry works, file auditing turns back on, with one stdout line saying so, and the entry goes to the file. If it fails, the entry goes to stdout only, with its error line. Once taken, the lock is held until Shelf exits, even if a later step fails. While another process holds the lock, this Shelf opens nothing but the lock file, so the other instance's files stay intact.

### Failure rule

v1 fails open, with one guard.

- Every entry is written to stdout as the `msg` `audit` copy, whether or not the file write worked. Shelf writes that line with an error check: it calls the `slog` handler's `Handle` directly and keeps the error, because `slog.Logger` drops handler errors.
- **One handler for all of stdout:** the audit copy and every ordinary log line go through one shared `slog` JSON handler on `os.Stdout`. Its internal mutex serializes `Handle` calls, so each line is one whole write. Audit lines can be up to 64 KiB, larger than `PIPE_BUF`, and two writers on the same pipe could interleave their bytes. Packages get derived handlers through `WithAttrs` and `WithGroup` only, which share that mutex; nothing opens a second handler or writes to `os.Stdout` directly.
- If the file write, any rotation step, the prune or the sync after the write fails, or more than 9 rotated files remain, the audited action goes ahead. Shelf writes a stdout error line that carries the request ID and the failed step. The next entry retries the step that failed: it reopens `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE` if the open failed (see [Append-only](#append-only)), syncs the directory if that failed, and prunes if too many rotated files remain. The failed entry is not sent again: the action already went ahead, and its record is the stdout copy.
- A failed sync after the write leaves the line in the file, possibly not durable, plus its stdout copy and the error line. A reader sees the line in both and the error under the same request ID.
- **Guard:** the action goes ahead only if at least one copy was written, the file or stdout. If both fail, the action fails with the generic error users see. For story 6 that means no session is created and the request gets the generic error page. Without the guard an audited event could leave no line anywhere, which would break INV-13.
- A stdout failure alone, with the file write working, lets the action go ahead.
- **The stdout copy can be lost:** while the file side fails, the stdout copy is the only record, and Docker can drop it without telling anyone. Docker's local log rotation (on Unraid a size and file-count cap, often small) deletes old lines, and the `mode=non-blocking` log option drops lines when its buffer is full. This is an accepted risk (see [Consequences](#consequences)). The install notes (story 7) name Unraid's Docker log size and file-count settings and warn against `mode=non-blocking`.
- **Future option:** fail closed, where any file failure fails the action, for example behind a config setting such as `audit_fail_closed`. To reconsider before E04 adds uploads and deletes.

### How this meets INV-13

- **What holds:** every audited event writes one JSON line with every INV-13 field: always to stdout, and to the file whenever file auditing is on. Whenever the log file is open, it is open append-only (`O_WRONLY|O_APPEND`). An event that can write neither copy fails, so no event goes unrecorded. Fail open changes neither the fields nor the open flags.
- **What is a reading, not plain text:** INV-13 says "writes one JSON line" and "The log file is opened append-only", which plainly means a file. While the file side fails, an event's only line is the stdout copy. Treating that as meeting INV-13 is an interpretation. The author chose to amend INV-13's wording with this record (2026-12-23) rather than rely on that reading. See item 6 under [Author answers](#author-answers-2026-12-23).
- **INV-11 is not involved:** INV-11 covers auth modes and insecure config combinations. Audit setup is neither, so starting with file auditing off does not touch it.

### Off-box copy (R2)

- Append-only does not stop a compromised Shelf process from deleting or rewriting its own files: the files belong to the Shelf user. The real control for R2 is a copy that user cannot reach.
- So every audit entry is also written as one `log/slog` JSON line to stdout, with `msg` `audit` and the same fields, whether or not the file write worked (see [Failure rule](#failure-rule)). Docker keeps container stdout in a file owned by root outside the container, which the Shelf user cannot edit. That local file is a stopgap: Docker or Unraid may rotate it too, so it is not the long-term record.
- **The off-box copy is a backup of `/config`.** The author already runs Unraid's Appdata Backup plugin on `/config`, which includes `<state dir>/audit/`. Shelf never changes a rotated file, but a compromised Shelf can rewrite its own files before a backup runs. What protects the record is an earlier backup kept outside the Shelf user's reach: it holds what was there when it ran.
- That backup counts as off-box only if its destination is off the server. A destination on the same array is an on-box copy: whoever can tamper with the server can tamper with it too. The install notes (story 7) say so, and also that:
  - the plugin's own retention setting limits how much off-box history exists;
  - the plugin stops the container during a backup, which drops in-memory sessions (AD-5), so the author is signed in again silently on the next request.
- Entries written since the last backup, and entries that reached only stdout while file auditing was off, are not in the backup. Until a backup runs, those exist only on the server.
- Never move or delete rotated files by hand (see [Files](#files)). The install notes say so.
- **Optional, for the install notes (story 7):** ship container logs off the server with Docker's `syslog` log driver, in the Unraid template's Extra Parameters, or another remote sink. For example:
  `--log-driver=syslog --log-opt syslog-address=tcp+tls://<host>:6514 --log-opt syslog-tls-ca-cert=/path/ca.pem`, plus `syslog-tls-cert` and `syslog-tls-key` if the sink needs a client certificate. The notes also say:
  - Over `tcp` or `tcp+tls`, Docker fails to start the container when the syslog host is unreachable, so a down syslog host stops Shelf from starting. That works against the fail-open choice above.
  - `mode=non-blocking` avoids blocking Shelf on a slow sink but can drop lines.
  - Do not use `udp://`: UDP drops entries without telling anyone and sends them unencrypted.
- Shelf itself makes no outbound connection for this. Shipping is the operator's Docker setting.
- `chattr +a` on the live file is not an option: it needs `CAP_LINUX_IMMUTABLE`, which the unprivileged container does not have, and an append-only inode cannot be renamed, which would block rotation.
- INV-14: the copy carries only the INV-13 fields, the same as the file. It adds no new field, so no new route for a secret.

### Not in this record

No Go code, config keys or install notes land with this record. Story 6 builds the writer and its tests in `internal/audit` and `internal/state`. Story 5 owns the config schema; if the author wants the numbers above to be settings, story 5 adds them. Story 7 writes the install notes.

## Evidence

The probe is a standard-library model of the writer above: one mutex-guarded writer on `os.Root`, size rotation, pruning, and fault injection at each step. It lives in scratch at `/data/shelf-scratch/1-4-auditprobe/` and is not part of the repo. Scenarios 3 to 5 scale the limits down so a short run crosses many rotations; the rules are the same.

Environment: Go 1.27.5, Linux 6.12.54-Unraid, on an Unraid user share (`shfs`, a FUSE filesystem, magic `0x65735546`), the same kind of filesystem as `/mnt/user/appdata`.

`go vet . && go run .`, verbatim output (exit 0):

```text
probe: /data/shelf-scratch/1-4-auditprobe/run, go1.27.5, kernel 6.12.54-Unraid, fs magic 0x65735546

[1] trigger at the byte limit (FileBytes=10485760, Keep=9, EntryBytes=65536)
  startup live size 10484860, live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  live fd is O_WRONLY|O_APPEND, not O_RDWR, not O_TRUNC
  after 3 x 300-byte entries: [{audit.jsonl 10485760}]
  PASS  live file is exactly 10485760 bytes and has not rotated
  after the 4th entry: [{audit.jsonl 300} {audit-000001.jsonl 10485760}]
  PASS  rotated before the write: audit-000001.jsonl = 10485760 bytes, new live file holds only t-4
  new live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  new live fd is O_WRONLY|O_APPEND, not O_RDWR, not O_TRUNC

[2] startup after a torn last line
  ids map[torn-1:1 torn-2:1], unparsable lines 1
  PASS  torn line stays as one unparsable line; the next entry starts on its own line
  706-byte file ending mid-line, then a 294-byte entry with FileBytes=1000: [{audit.jsonl 294} {audit-000001.jsonl 706}]; new live file starts with "{"
  PASS  the pending newline counts in the trigger (706+1+294 > 1000), and the fresh file starts with the entry, not a blank line

[3] concurrent writers across rotations (FileBytes=65536, Keep=100000)
  live fd after the run flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  live fd is O_WRONLY|O_APPEND, not O_RDWR, not O_TRUNC
  16 goroutines x 1000 entries in 1m40.101s (160 entries/s, fsync per entry)
  files 43 (1 live + 42 rotated), total 2782177 bytes, largest 65395 bytes, rotated audit-000001.jsonl to audit-000042.jsonl
  write errors 0; ids seen exactly once 16000 of 16000; missing or duplicated 0; distinct ids in files 16000; unparsable lines 0
  PASS  every entry appears exactly once across all files
  PASS  no file exceeds FileBytes
  mid-run snapshot of the live file (15128 bytes) is now audit-000015.jsonl (65384 bytes)
  PASS  bytes written before rotation are unchanged after it (snapshot is a prefix of the rotated file)
  PASS  the stdout copy has one msg=audit line per entry, 16000 in all

[4] flood (FileBytes=65536, Keep=9, EntryBytes=4096; bound 10 x 65536 = 655360)
  8000 entries of 300 bytes; write errors 0; largest total seen after any write 654000 bytes; final total 638296 bytes
  final files: [{audit.jsonl 49696} {audit-000028.jsonl 65400} {audit-000029.jsonl 65400} {audit-000030.jsonl 65400} {audit-000031.jsonl 65400} {audit-000032.jsonl 65400} {audit-000033.jsonl 65400} {audit-000034.jsonl 65400} {audit-000035.jsonl 65400} {audit-000036.jsonl 65400}]
  pruned 27 files, audit-000001.jsonl first, audit-000027.jsonl last
  PASS  total audit bytes never exceeded 655360
  PASS  exactly 9 rotated files kept
  PASS  the kept files are the newest numbers; pruning went oldest number first
  4096-byte entry with EntryBytes=4096: <nil>; 4097-byte entry: size: audit: entry too large, may proceed true, stdout copies 1, error lines 1
  PASS  an entry over EntryBytes is refused by the file; its stdout copy and an error line are written

[5] failure injection, fail open (FileBytes=1000, Keep=2, EntryBytes=4096)
  presync  file: presync: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step presync); next entry: <nil>, in files: 1; total 2100 bytes
  PASS  presync failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  rename   file: rename: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step rename); next entry: <nil>, in files: 1; total 2100 bytes
  PASS  rename failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  open     retry with a stray audit.jsonl: stray kept 1, retry entry in it: true
  PASS  the retry appends to a stray audit.jsonl (no O_EXCL), never truncates it
  open     file: open: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step open); next entry: <nil>, in files: 1; total 2275 bytes
  PASS  open failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  dirsync  file: dirsync: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step dirsync); next entry: <nil>, in files: 1; total 1975 bytes
  PASS  dirsync failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  prune    file: prune: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step prune); next entry: <nil>, in files: 1; total 1975 bytes
  PASS  prune failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  write    file: write: injected; may proceed: true; in files: 0; stdout copies: 1; error lines: 1 (step write); next entry: <nil>, in files: 1; total 2275 bytes
  PASS  write failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  postsync file: postsync: injected; may proceed: true; in files: 1; stdout copies: 1; error lines: 1 (step postsync); next entry: <nil>, in files: 1; total 2100 bytes
  PASS  postsync failure: action goes ahead; one stdout copy and one error line naming the step and request ID; next entry reaches the file
  stdout   file: <nil>; stdout: stdout: injected; may proceed: true; in files: 1
  PASS  stdout failure alone: the file copy exists, the action goes ahead
  both     file: write: injected; stdout: stdout: injected; may proceed: false; in files: 0; stdout copies: 0
  PASS  both copies fail: the call reports that the action must fail
  live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  live fd is O_WRONLY|O_APPEND after the failures
  final files: [{audit.jsonl 600} {audit-000007.jsonl 900} {audit-000008.jsonl 900}]

[6] rotated file numbers past 999999
  audit-999999.jsonl -> 999999 true; audit-1000000.jsonl -> 1000000 true; audit-12345.jsonl -> false; audit-00001x.jsonl -> false
  PASS  6 digits is a minimum width; longer numbers parse, malformed names do not

[7] startup failures, then recovery
  held lock  startup: [lock: resource temporarily unavailable]; off lines 1 (step lock)
  held lock  while blocked: file lock: resource temporarily unavailable, may proceed true, stdout copies 1, in files 0
  held lock  after the fix: file <nil>, stdout copies 1, in files 1, "on again" lines 1, live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  held lock: starts with file auditing off, one error line naming step "lock"; while blocked each entry retries setup and still reaches stdout
  PASS  held lock: once the cause is removed the next entry reaches the file, with one "on again" line
  unwritable startup: [open: openat audit.jsonl: permission denied]; off lines 1 (step open)
  unwritable while blocked: file open: openat audit.jsonl: permission denied, may proceed true, stdout copies 1, in files 0
  unwritable after the fix: file <nil>, stdout copies 1, in files 1, "on again" lines 1, live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  unwritable: starts with file auditing off, one error line naming step "open"; while blocked each entry retries setup and still reaches stdout
  PASS  unwritable: once the cause is removed the next entry reaches the file, with one "on again" line

RESULT: PASS
```

What it shows:

- **Trigger (1):** at exactly 10,485,760 bytes the file does not rotate; the next entry rotates it first and is the only line in the new live file.
- **Append-only (1, 3, 5):** the live fd's flags are `02502001` at startup, after rotations and after injected failures: `O_WRONLY` and `O_APPEND`, plus the `O_LARGEFILE`, `O_NOFOLLOW` and `O_CLOEXEC` bits explained under [Append-only](#append-only). No `O_RDWR`. A snapshot of the live file taken mid-run is an exact prefix of the rotated file its inode became.
- **Torn line (2):** a crash mid-line leaves one unparsable line; the next entry is intact. When the torn file is near the limit, the pending newline counts in the trigger (706 + 1 + 294 > 1000), the file rotates, and the fresh live file starts with the entry, not a blank line.
- **No loss (3):** 16,000 concurrent entries across 42 rotations, each request ID exactly once, and the stdout copy has one line per entry.
- **Disk bound (4):** after every one of 8,000 writes the total stayed within 10 × the file limit, with 9 rotated files kept and the oldest numbers pruned first. The file refuses an entry over the limit; its stdout copy and an error line are still written.
- **Fail open (5):** a failure at each file step (pre-rename sync, rename, open, directory sync, prune, write, post-write sync) lets the action go ahead, with exactly one stdout copy and one stdout error line naming the step and the request ID. The entry is not in the file, except after a failed post-write sync, where the line is there once. The next, new entry reaches the file. After a failed post-rotation open, a stray `audit.jsonl` is appended to by the retry and kept intact. A stdout failure alone also lets the action go ahead, with the file copy written. When both fail, the call reports that the action must fail, and no copy exists.
- **Startup and recovery (7):** with the lock held by another open file description, or with a directory Shelf cannot write, the writer starts with file auditing off and logs one error line naming the step (`lock`, `open`). While the cause remains, each entry retries the setup, fails at the same step and still reaches stdout. Once the lock is released or the directory made writable, the next entry reaches the file, with one "on again" line, on an `O_WRONLY|O_APPEND` fd.
- **Numbering (6):** names past `audit-999999.jsonl` parse; malformed names do not.
- **Rate:** about 160 fsynced entries a second on `shfs` (157 to 162 across the probe runs); the flood estimate above uses it.
- **Shared handler:** every stdout line in the probe, audit copies and error lines alike, goes through the one handler passed to `Open`.
- **Not shown:** Docker's own log handling (rotation, `mode=non-blocking`, the syslog driver) is outside the probe. The injected write failure fires before the `Write` call, so a real short write, which leaves a partial line, is covered only by the torn-line rule in (2). The bound in (4) is measured after each write; the bound during a rotation, when 10 rotated files exist for a moment, rests on the argument under [Numbers](#numbers). The startup lock is exercised only within one process (a second open file description holding the `flock`), not across two containers.

## Consequences

- **Easier:** story 6 has fixed numbers, file names and steps to test. Backups copy each rotated file once. The audit files use at most 100 MiB, apart from an oversized file left by an earlier, larger limit until it is pruned.
- **Harder:** Shelf owns about 300 lines of rotation code and the tests below.
- **Accepted cost:** history older than 100 MiB of entries is deleted. The off-box copy is the long-term record.
- **Accepted cost:** an fsync per entry. At about 160 a second on `shfs`, that is far above a single user's sign-ins, and it is what keeps an entry from being lost in a crash.
- **Accepted cost:** when the file side fails (a full `/config`, a held lock, an unwritable directory), the event is only in stdout, which the `/config` backup does not hold. Docker can drop that copy without telling anyone, through its log rotation (Unraid's shared size and file-count cap, often small) or `mode=non-blocking`. The startup error line, or the per-entry error line, is the signal; the operator has to watch the container log for it. Each entry retries the setup, so file auditing comes back by itself once the cause is gone.
- **Accepted cost:** an action fails only when both copies fail.
- **Risk:** a flood of refused identities rolls the local history over in under an hour (see [Numbers](#numbers)). The stdout copy keeps it while Docker keeps the container log, and the optional syslog driver keeps it off the server. The author kept one entry per refusal. The flood also slows every legitimate sign-in and audited action, which queue on the same mutex and fsync.
- **Risk:** the prune deletes files. The code that deletes takes a name built from a number only, through the `os.Root`, so it cannot reach another file.

## Confirmation

Story 6's audit tests:

- **Flags:** the live fd's `/proc/self/fdinfo` flags have the `O_WRONLY` and `O_APPEND` bits set and the `O_RDWR` bit clear, at startup and after a rotation. The test checks individual bits, not the whole value. It reads `/proc` with `os.ReadFile`, which `forbidigo` allows only in `internal/state`, so the test lives in `internal/state`'s tests.
- **Trigger:** a live file at exactly the limit does not rotate; the next entry rotates it and is the first line of the new live file. The tests may set a smaller limit; the rule is the same.
- **No loss:** concurrent writers across many rotations; every request ID counted exactly once across all files, and every line parses.
- **Unchanged bytes:** bytes written before a rotation are a prefix of the rotated file afterwards.
- **Retention:** after many rotations exactly 9 rotated files remain, the newest numbers.
- **Bound:** the total bytes in `<state dir>/audit/` never exceed 10 × the file limit, checked after each write.
- **Large entry:** the file refuses an entry over 64 KiB; its stdout copy and an error line are still written, and the action goes ahead.
- **Torn line:** startup after a file that ends mid-line; the next entry is on its own line.
- **Pending newline:** a torn file whose size plus the pending `\n` plus the entry crosses the limit rotates first, and the fresh live file starts with the entry, not a blank line.
- **Stray file:** after a failed post-rotation open, a stray `audit.jsonl` is appended to by the retry, never truncated.
- **Fail open:** an injected failure at each file step (pre-rename sync, rename, open, directory sync, prune, write) means no file line, exactly one stdout copy, one stdout error line with the request ID and the step, and a session that is still created; the next, new entry reaches the file.
- **Post-write sync:** an injected failure of the sync after the write means the line is in the file once, with one stdout copy and one error line under the same request ID, and the session is created; the next entry reaches the file.
- **Stdout fails alone:** the file line is written and the session is created.
- **Both copies fail:** a file failure plus a failing stdout writer means no session and the generic error page.
- **Single writer:** with the lock file held by another process, Shelf starts with file auditing off, logs one error line naming the `lock` step, writes nothing in `<state dir>/audit/`, and still writes stdout copies. After the other process releases the lock, the next entry takes it and reaches the file, with one "on again" line.
- **Startup failures:** an injected failure of each startup step (lock, open, last-byte read, rotation, prune), and a `<state dir>/audit/` Shelf cannot write, each start Shelf with file auditing off, one error line naming the step, and stdout copies still written. After the cause is removed, the next entry reaches the file. Once taken, the lock stays held when a later step fails.
- **Numbering:** a directory holding `audit-999999.jsonl` rotates next to `audit-1000000.jsonl`, and ordering and pruning still go by number.
- **Stdout copy:** one `msg` `audit` line per entry, with the same fields.
- **One handler:** audit copies and ordinary log lines go through one shared handler; with concurrent writers of large audit lines and ordinary lines, every stdout line parses as one JSON object.
- `forbidigo` keeps the file calls inside `internal/state` (INV-01).

## Author answers (2026-12-23)

The author accepted the record with these answers on 2026-12-23.

1. **Numbers:** keep the 10 MiB trigger and 9 rotated files, 100 MiB in all.
2. **Fail closed or open:** fail open for v1, with the guard that at least one copy is written ([Failure rule](#failure-rule)); fail closed stays a future option.
3. **Stdout copy:** yes, every entry also goes to stdout.
4. **Off-box route:** the existing Appdata Backup plugin on `/config`, off-box only if its destination is off the server; the Docker `syslog` driver over `tcp+tls` is optional.
5. **Refusal flood:** keep one entry per refusal; E01-REQ-21 is unchanged and the flood risk stays under [Consequences](#consequences).
6. **INV-13 amended.** INV-13 now says the line goes to the audit log file and to stdout, and that while the file cannot be written the stdout line is the record. The file, whenever open, is opened append-only.

## Links

- Implements [INV-13](../../../docs/security-invariants.md#inv-13--everything-that-changes-state-is-audited) for rotation. Keeps INV-01 (`state`), INV-14 and INV-15.
- Threat R2 in the [threat model](../threat-model.md). Its check reads "Docs + config test". v1 has no audit config key, so R2's check is story 7's install notes plus story 6's audit tests above.
- Audit convention, Mounts and deferred decisions in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- [Story 6](../tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md) builds the writer (E01-REQ-21).
- The [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md) is the format this record follows.
