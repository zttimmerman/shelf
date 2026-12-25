# Audit log

Shelf writes one entry for each audited event (INV-13), to the audit file and to stdout. This page is the contract for the entry format and the file layout. `internal/audit` and `internal/state` implement it. The [audit rotation ADR](../_bmad-output/initiative-shelf-v1/decision-record-audit-rotation/decision-record-audit-rotation.md) says why it works this way.

## An entry

One JSON object on one line, with exactly these fields, all strings and always present:

| Field | Value |
|---|---|
| `ts` | When the entry was written: RFC 3339 in UTC, always with six decimals, such as `2026-12-25T09:30:00.123456Z` |
| `request_id` | The request's ID, as in the request log line and on error pages |
| `sub` | The account's login, or empty if the request had no valid one |
| `source_ip` | The client's IP address: from `X-Forwarded-For` if a trusted proxy sent the request, otherwise the peer's |
| `action` | What was done |
| `root` | The folder's name, or empty if the event is about no folder |
| `path` | The path inside the folder, or empty |
| `result` | How it ended |

The story that adds an event defines its `action` and `result` values here. An entry never holds anything else (INV-14).

```json
{"ts":"2026-12-25T09:30:00.123456Z","request_id":"K3V0XJ5T2N7QW4R8YB6MZC1DAE","sub":"alice@example.com","source_ip":"100.64.0.1","action":"sign-in","root":"","path":"","result":"ok"}
```

The stdout copy is a log line with `msg` `audit`, holding the same fields with the same values, plus the log's own `time`, `level` and `msg`.

## Events

| `action` | `result` | When |
|---|---|---|
| `sign-in` | `ok` | A listed account gets a new session. The entry is written first, so a session never exists without one. Later requests in the session write nothing |
| `sign-in` | `refused` | A request to a page came with a login that no group lists, or with no valid login. Every such request writes an entry |

A client that keeps getting refused can push older entries out of the files ([limits](#files)). The stdout copy is separate.

## Files

Everything is in the folder `audit` in the [state directory](config.md#the-state-directory), such as `/config/state/audit/`. Shelf creates the folder with mode 0700 and the files with mode 0600.

| Name | What it is |
|---|---|
| `audit.jsonl` | The live file. Shelf only ever appends to it |
| `audit-000001.jsonl`, `audit-000002.jsonl`, … | Rotated files, which never change. The highest number is the newest. The number has at least 6 digits: `audit-1000000.jsonl` follows `audit-999999.jsonl`. Order them by number, not by name or time |
| `lock` | Empty. The running Shelf holds an exclusive `flock` on it |

| Limit | Value |
|---|---|
| Live file | 10,485,760 bytes (10 MiB). An entry that would take it past that goes to a new live file |
| Rotated files | The newest 9. Shelf deletes older ones, and logs each name on stdout: `audit file deleted` |
| One entry | 65,536 bytes (64 KiB), its newline included. A larger one goes to stdout only |
| All files | 104,857,600 bytes (100 MiB) |

**Do not move, change or delete these files.** Shelf numbers the next rotated file one above the highest it finds, so a number could come round again. Copy them instead. If the live file is moved or deleted, Shelf keeps writing to the file it has open, so new entries do not reach `audit.jsonl`: stdout has the only dependable copy, and there is no error line, until Shelf restarts or the next rotation is due. That rotation logs one error, for the step `rename`, and the entry after it goes to a new `audit.jsonl`.

Shelf leaves files with other names alone.

## Reading it

- **Skip lines that do not parse.** A crash or a full disk can leave a torn line. The next entry then starts on a new line, which can also leave a blank line. Neither is a lost entry: an entry that failed is on stdout.
- An entry is in one file only, and never twice.
- Entries of requests that ran at the same time may be slightly out of `ts` order.

## When the file cannot be written

The action goes ahead, and the stdout copy is the record. The action fails only if stdout fails as well.

| Stdout line | Level | Meaning |
|---|---|---|
| `audit file off, entries go to stdout only` | `ERROR` | The audit file could not be opened when Shelf started. Has `step` and `error` |
| `audit file write failed` | `ERROR` | One entry failed. Has its `request_id`, `step` and `error` |
| `audit file on again` | `INFO` | The file works again after a failed start |

Each new entry first retries the step that failed. Shelf does not write a failed entry to the file later. `step` is one of:

| Step | What failed |
|---|---|
| `dir` | Opening the state directory, or creating or opening the `audit` folder |
| `lock` | Taking the lock. Either another process holds it, such as a second Shelf on this state directory, or Shelf cannot create or open the lock file, for example in a folder it cannot write. The line's `error` tells which |
| `open` | Opening `audit.jsonl` |
| `dirsync` | Syncing the `audit` folder to disk |
| `presync` | Syncing the live file before a rotation |
| `rename` | Renaming the live file to its number |
| `lastbyte` | Reading the live file's last byte, to see if its last line is torn |
| `prune` | Deleting old rotated files |
| `size` | The entry is over the limit |
| `write` | Writing the entry. Part of it may be in the file, as a torn line |
| `postsync` | Syncing the file after the entry was written. The entry is probably in the file, but may not survive a crash. If the retry of that sync fails too, the entry that met it is not in the file |

For every other step the entry is not in the file.
