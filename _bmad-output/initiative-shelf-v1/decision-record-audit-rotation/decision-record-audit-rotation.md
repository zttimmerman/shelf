---
title: "ADR: Shelf rotates its audit log by size and keeps 9 rotated files"
template: decision-record
version: 1.0.0
status: draft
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

Proposed, 2026-12-23. It answers the "Audit log rotation and retention" row of the architecture's deferred decisions and covers E01-REQ-05. Story 6 builds the writer to these rules and tests them. The author decides the numbers and the questions under [Questions for the author](#questions-for-the-author).

## Context

- [INV-13](../../../docs/security-invariants.md#inv-13--everything-that-changes-state-is-audited) requires one JSON line per audited event (timestamp, request ID, `sub`, source IP, action, root, path, result) in a file opened append-only. This record changes neither the fields nor the invariant.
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
6. A failure to audit fails the audited action, never the other way round.

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Shelf rotates by size, keeping a fixed number of numbered files, in about 300 lines of standard library (the size of the probe's writer)** | One process owns every byte, so rotation and writes share a mutex. Rename moves no bytes, so nothing is lost or copied twice. Hard disk bound. No dependency | Shelf owns the code and its tests |
| B. An outside `logrotate` with `copytruncate` | No rotation code in Shelf | `copytruncate` truncates the live file, which breaks INV-13, and loses lines written between the copy and the truncate. Unraid has no logrotate for appdata, so the operator would have to set it up |
| C. An outside `logrotate` with rename and a signal to reopen | No truncation | Unraid has no logrotate for appdata. Shelf must handle a signal to reopen; lines written between the rename and the reopen go to the renamed file, so the bound depends on the outside tool |
| D. A library such as `gopkg.in/natefinch/lumberjack.v2` | Known code | A dependency (INV-15) for what option A does in about 300 lines. Its default prunes by age and count using file names that carry a timestamp, so ordering follows the clock |
| E. Rotation by time (daily) | Files map to days | Gives no disk bound: a flood in one day fills `/config`. Adds a clock dependency to ordering |
| F. No rotation | Simplest | No disk bound; the file grows until `/config` fills |

## Decision

We will use **option A**: Shelf rotates the audit log itself, by size only, and keeps a fixed number of rotated files. No time trigger.

### Files

- Directory `/config/audit/`, mode `0700`, created by `state`. Files are mode `0600`.
- The live file is `audit.jsonl`.
- Rotated files are `audit-NNNNNN.jsonl`, where `NNNNNN` is 1 plus the highest number already in the directory, zero-padded to at least 6 digits (`audit-000001.jsonl`, `audit-000002.jsonl`, …). Six digits is a minimum width, not a limit: after `audit-999999.jsonl` comes `audit-1000000.jsonl`, and the parser accepts any number of digits from 6 up. Order and pruning go by that number, never by the clock or mtime. A rotated file never changes after its rename.
- The operator must not move or delete rotated files; Shelf prunes them. If the operator does, numbering restarts from the highest number left (from 1 if none is left), and names a backup already holds come round again. The install notes (story 7) say so.
- A lock file, `/config/audit/lock`, holds an exclusive lock while Shelf runs (see [Startup](#startup)).
- `state` opens `/config/audit/` as an `os.Root` and reaches every audit file through it, by these fixed names only.

### Numbers

| Rule | Value |
|---|---|
| Rotation trigger | Before a write, if the live file is non-empty and its size plus the entry would exceed **10,485,760 bytes** (10 MiB), rotate first |
| Retention | The newest **9** rotated files |
| Largest entry | **65,536 bytes** (64 KiB), newline included. A larger entry is refused with an error |
| Disk bound | 10 files × 10,485,760 = **104,857,600 bytes** (100 MiB): the live file plus 9 rotated files, each at most 10 MiB |

The bound holds at every moment, not only between writes, with one exception: a live file left larger than 10 MiB by an earlier, larger setting is rotated at startup as it is, and counts against the disk until it is pruned 9 rotations later. Apart from that, during a rotation there are briefly 10 rotated files and an empty live file, which is still at most 10 × 10 MiB. The prune then runs before the entry is written.

How long that lasts, from a sign-in entry of about 300 bytes (100 MiB holds about 349,000 of them):

- **Normal use.** One user, sessions of at most 12 hours (AD-5), and a session made again after each restart. Even at 200 entries a day, which E04's downloads and changes might reach, the files hold about 4.8 years of history.
- **A flood of refused identities.** Each refusal writes one entry (E01-REQ-21), and each entry is fsynced. The probe below wrote about 160 entries a second on the same kind of Unraid user share that holds appdata. At that rate a flood rolls the whole 100 MiB over in about 36 minutes, and the oldest history is gone. Only a device on the tailnet can reach Shelf, through Tailscale Serve, so a flood needs a tailnet member. The stdout copy (below) still has every entry once the operator ships it off the server. A flood also slows everyone else: every audited action, legitimate sign-ins included, waits on the same mutex and an fsync per entry, so at about 160 entries a second a flood queues real sign-ins behind it. Coalescing refusals is a question for the author.

### Rotation steps

All under the writer's single mutex. The lock file (see [Startup](#startup)) makes this Shelf the only writer to the directory, so a second instance on the same appdata cannot overwrite a rotated file:

1. `Sync` the live file (the pre-rename sync).
2. Check that the next `audit-NNNNNN.jsonl` does not exist, then rename `audit.jsonl` to it. The old fd now names a rotated file; Shelf never writes to it again and closes it.
3. Open a new `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE|O_EXCL`, mode `0600`.
4. Sync the directory, so the rename and the new file survive a crash.
5. Prune: delete rotated files beyond 9, lowest number first. Each deletion is logged to stdout with the file name.
6. Write the entry to the new live file, then `Sync`.

### Append-only

- The live file is opened in exactly two places, with fixed flags: `O_WRONLY|O_APPEND|O_CREATE` at startup and `O_WRONLY|O_APPEND|O_CREATE|O_EXCL` after a rotation. Never `O_RDWR`, never `O_TRUNC`. The kernel's stored flags also carry bits Shelf does not ask for: Go adds `O_CLOEXEC`, `os.Root` opens with `O_NOFOLLOW`, and 64-bit Linux sets `O_LARGEFILE`.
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

1. Open `/config/audit/lock` (`O_WRONLY|O_CREATE`, mode `0600`) and take an exclusive, non-blocking `flock` on it (`syscall.Flock` with `LOCK_EX|LOCK_NB`, standard library). If another process holds it, refuse to start. The lock is held until Shelf exits.
2. Open `audit.jsonl` with `O_WRONLY|O_APPEND|O_CREATE`, mode `0600`, and read its size.
3. If the file is already at or over 10 MiB, rotate. The new live file is empty, so no newline is pending.
4. If the live file is non-empty, read its last byte through a separate read-only open. If that byte is not `\n` (a crash mid-write), the first write starts with `\n`, so the torn line stays one unparsable line and the next entry starts on its own line.
5. Prune.

After a failed or short write, the next write also starts with `\n`.

If any startup step fails (the lock, the open, the last-byte read, the rotation or the prune), Shelf logs which step and why to stdout and refuses to start (fail closed, as INV-11).

### Failure rule

- If the write, the pre-rename sync, any other rotation step or a prune fails, or more than 9 rotated files remain, the entry is not written and the call returns an error. The audited action then fails with the generic error users see (fail closed, as INV-11). For story 6 that means no session is created and the request gets the generic error page. The error, with its request ID, goes to the stdout log.
- The next write retries the step that failed: it reopens `audit.jsonl` if the open failed, syncs the directory if that failed, and prunes if too many rotated files remain.
- One case writes the line but still returns an error: the `Sync` after the write. Once the `Write` succeeds, the stdout copy is written. If the `Sync` then fails, the call returns an error, the action fails, and an error line goes to stdout under the same request ID, so a reader of either copy can see the action did not complete. The entry is not retried; a new attempt is a new request with its own entry. An audit entry for an action that then failed is the safe side of that trade.

### Off-box copy (R2)

- Append-only does not stop a compromised Shelf process from deleting or rewriting its own files: the files belong to the Shelf user. The real control for R2 is a copy that user cannot reach.
- So every audit entry is also written as one `log/slog` JSON line to stdout, with `msg` `audit` and the same fields, as soon as the file write succeeds and before its `Sync`. Docker keeps container stdout in a file owned by root outside the container, which the Shelf user cannot edit. That local file is a stopgap: Docker or Unraid may rotate it too, so it is not the long-term record.
- The install notes (story 7) tell the operator to:
  - ship container logs off the server with Docker's `syslog` log driver (in the Unraid template's Extra Parameters, for example `--log-driver=syslog --log-opt syslog-address=tcp+tls://<host>:6514`), or another remote sink they run. The notes say not to use `udp://`: UDP drops entries without telling anyone and sends them unencrypted;
  - include `/config/audit/` in backups. Rotated files never change, so incremental backups copy each one once, as long as nobody moves or deletes them (see [Files](#files)).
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

[3] concurrent writers across rotations (FileBytes=65536, Keep=100000)
  live fd after the run flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  live fd is O_WRONLY|O_APPEND, not O_RDWR, not O_TRUNC
  16 goroutines x 1000 entries in 1m39.001s (162 entries/s, fsync per entry)
  files 43 (1 live + 42 rotated), total 2782179 bytes, largest 65402 bytes, rotated audit-000001.jsonl to audit-000042.jsonl
  write errors 0; ids seen exactly once 16000 of 16000; missing or duplicated 0; distinct ids in files 16000; unparsable lines 0
  PASS  every entry appears exactly once across all files
  PASS  no file exceeds FileBytes
  mid-run snapshot of the live file (14612 bytes) is now audit-000015.jsonl (65392 bytes)
  PASS  bytes written before rotation are unchanged after it (snapshot is a prefix of the rotated file)
  PASS  the stdout copy has one msg=audit line per entry, 16000 in all

[4] flood (FileBytes=65536, Keep=9, EntryBytes=4096; bound 10 x 65536 = 655360)
  8000 entries of 300 bytes; write errors 0; largest total seen after any write 653700 bytes; final total 638296 bytes
  final files: [{audit.jsonl 49696} {audit-000028.jsonl 65400} {audit-000029.jsonl 65400} {audit-000030.jsonl 65400} {audit-000031.jsonl 65400} {audit-000032.jsonl 65400} {audit-000033.jsonl 65400} {audit-000034.jsonl 65400} {audit-000035.jsonl 65400} {audit-000036.jsonl 65400}]
  pruned 27 files, audit-000001.jsonl first, audit-000027.jsonl last
  PASS  total audit bytes never exceeded 655360
  PASS  exactly 9 rotated files kept
  PASS  the kept files are the newest numbers; pruning went oldest number first
  4096-byte entry with EntryBytes=4096: <nil>; 4097-byte entry: audit: entry too large
  PASS  an entry over EntryBytes is refused

[5] failure injection (FileBytes=1000, Keep=2, EntryBytes=4096)
  presync  first write: presync: injected; in files: 0; retry: <nil>; in files: 1; total 2100 bytes
  PASS  presync failure: not written, error returned; retry writes it once
  rename   first write: rename: injected; in files: 0; retry: <nil>; in files: 1; total 2100 bytes
  PASS  rename failure: not written, error returned; retry writes it once
  open     first write: open: injected; in files: 0; retry: <nil>; in files: 1; total 2100 bytes
  PASS  open failure: not written, error returned; retry writes it once
  dirsync  first write: dirsync: injected; in files: 0; retry: <nil>; in files: 1; total 2100 bytes
  PASS  dirsync failure: not written, error returned; retry writes it once
  prune    first write: prune: injected; in files: 0; retry: <nil>; in files: 1; total 2100 bytes
  PASS  prune failure: not written, error returned; retry writes it once
  write    first write: write: injected; in files: 0; retry: <nil>; in files: 1; total 2400 bytes
  PASS  write failure: not written, error returned; retry writes it once
  postsync write: request_id x-postsync: postsync: injected; in files: 1; stdout copies: 1; stdout error lines: 1; next entry: <nil>, in files: 1
  PASS  post-write sync failure: line and stdout copy written once, error names the request ID, next write succeeds
  live fd flags:	02502001 = O_WRONLY|O_APPEND|O_LARGEFILE|O_NOFOLLOW|O_CLOEXEC
  PASS  live fd is O_WRONLY|O_APPEND after the failures
  final files: [{audit.jsonl 300} {audit-000007.jsonl 900} {audit-000008.jsonl 900}]

[6] rotated file numbers past 999999
  audit-999999.jsonl -> 999999 true; audit-1000000.jsonl -> 1000000 true; audit-12345.jsonl -> false; audit-00001x.jsonl -> false
  PASS  6 digits is a minimum width; longer numbers parse, malformed names do not

RESULT: PASS
```

What it shows:

- **Trigger (1):** at exactly 10,485,760 bytes the file does not rotate; the next entry rotates it first and is the only line in the new live file.
- **Append-only (1, 3, 5):** the live fd's flags are `02502001` at startup, after rotations and after injected failures: `O_WRONLY` and `O_APPEND`, plus the `O_LARGEFILE`, `O_NOFOLLOW` and `O_CLOEXEC` bits explained under [Append-only](#append-only). No `O_RDWR`. A snapshot of the live file taken mid-run is an exact prefix of the rotated file its inode became.
- **Torn line (2):** a crash mid-line leaves one unparsable line; the next entry is intact.
- **No loss (3):** 16,000 concurrent entries across 42 rotations, each request ID exactly once, and the stdout copy has one line per entry.
- **Disk bound (4):** after every one of 8,000 writes the total stayed within 10 × the file limit, with 9 rotated files kept and the oldest numbers pruned first. An entry over the limit is refused.
- **Failure (5):** a failure at each step before the write (pre-rename sync, rename, open, directory sync, prune, write) leaves the entry unwritten and returns the error; the retry writes it exactly once. A failure of the sync after the write leaves the line and its stdout copy written once, returns an error naming the request ID, adds a stdout error line under that request ID, and the next write succeeds.
- **Numbering (6):** names past `audit-999999.jsonl` parse; malformed names do not.
- **Rate:** about 160 fsynced entries a second on `shfs` (162 in this run and the one before, 157 in an earlier one); the flood estimate above uses it.
- **Not shown:** the injected write failure fires before the `Write` call, so a real short write, which leaves a partial line, is covered only by the torn-line rule in (2). The bound in (4) is measured after each write; the bound during a rotation, when 10 rotated files exist for a moment, rests on the argument under [Numbers](#numbers). The probe does not exercise the startup lock file (`flock`); story 6's tests do.

## Consequences

- **Easier:** story 6 has fixed numbers, file names and steps to test. Backups copy each rotated file once. The audit files use at most 100 MiB, apart from an oversized file left by an earlier, larger limit until it is pruned.
- **Harder:** Shelf owns about 300 lines of rotation code and the tests below.
- **Accepted cost:** history older than 100 MiB of entries is deleted. The off-box copy is the long-term record.
- **Accepted cost:** an fsync per entry. At about 160 a second on `shfs`, that is far above a single user's sign-ins, and it is what keeps an entry from being lost in a crash.
- **Accepted cost:** if the audit log cannot be written, sign-in fails. A full `/config` stops new sessions until the operator frees space.
- **Risk:** a flood of refused identities rolls the local history over in under an hour (see [Numbers](#numbers)). The stdout copy keeps it, if the operator ships it. The flood also slows every legitimate sign-in and audited action, which queue on the same mutex and fsync.
- **Risk:** the prune deletes files. The code that deletes takes a name built from a number only, through the `os.Root`, so it cannot reach another file.

## Confirmation

Story 6's audit tests:

- **Flags:** the live fd's `/proc/self/fdinfo` flags have the `O_WRONLY` and `O_APPEND` bits set and the `O_RDWR` bit clear, at startup and after a rotation. The test checks individual bits, not the whole value. It reads `/proc` with `os.ReadFile`, which `forbidigo` allows only in `internal/state`, so the test lives in `internal/state`'s tests.
- **Trigger:** a live file at exactly the limit does not rotate; the next entry rotates it and is the first line of the new live file. The tests may set a smaller limit; the rule is the same.
- **No loss:** concurrent writers across many rotations; every request ID counted exactly once across all files, and every line parses.
- **Unchanged bytes:** bytes written before a rotation are a prefix of the rotated file afterwards.
- **Retention:** after many rotations exactly 9 rotated files remain, the newest numbers.
- **Bound:** the total bytes in `/config/audit/` never exceed 10 × the file limit, checked after each write.
- **Large entry:** an entry over 64 KiB is refused with an error.
- **Torn line:** startup after a file that ends mid-line; the next entry is on its own line.
- **Fail closed:** an injected failure at each step before the write (pre-rename sync, rename, open, directory sync, prune, write) means no entry, an error, and no session; the next write succeeds.
- **Post-write sync:** an injected failure of the sync after the write means the line and its stdout copy are written once, the call returns an error, a stdout error line carries the same request ID, and no session is created; the next write succeeds.
- **Single writer:** with the lock file held by another process, Shelf refuses to start.
- **Startup fails closed:** an injected failure of each startup step (lock, open, last-byte read, rotation, prune) stops Shelf with a log line naming the step.
- **Numbering:** a directory holding `audit-999999.jsonl` rotates next to `audit-1000000.jsonl`, and ordering and pruning still go by number.
- **Stdout copy:** one `msg` `audit` line per entry, with the same fields.
- `forbidigo` keeps the file calls inside `internal/state` (INV-01).

## Questions for the author

1. **Numbers:** a 10 MiB trigger and 9 rotated files, so 100 MiB in all. Smaller or larger?
2. **Fail closed:** sign-in fails when the audit entry cannot be written. Accept that, knowing a full `/config` blocks sign-in?
3. **Stdout copy:** every audit entry also goes to stdout as a slog line. Accept?
4. **Off-box route:** which will you run: Docker's `syslog` driver over `tcp+tls` to a host you name, another sink, or backups of `/config/audit/` only?
5. **Refusal flood:** E01-REQ-21 says one entry per refusal. Keep that, or coalesce repeated refusals of the same identity (for example one entry per identity per minute, with a count)? A flood both rolls over the local history in about 36 minutes and slows every legitimate sign-in and audited action, since all of them wait on one mutex and an fsync per entry (about 160 a second). Coalescing would need a change to E01-REQ-21.

## Links

- Implements [INV-13](../../../docs/security-invariants.md#inv-13--everything-that-changes-state-is-audited) for rotation. Keeps INV-01 (`state`), INV-14 and INV-15.
- Threat R2 in the [threat model](../threat-model.md). Its check reads "Docs + config test". v1 has no audit config key, so R2's check is story 7's install notes plus story 6's audit tests above.
- Audit convention, Mounts and deferred decisions in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- [Story 6](../tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md) builds the writer (E01-REQ-21).
- The [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md) is the format this record follows.
