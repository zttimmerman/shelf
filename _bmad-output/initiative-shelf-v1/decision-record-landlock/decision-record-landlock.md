---
title: "ADR: Landlock is best-effort in v1, with one startup warning"
template: decision-record
version: 1.0.0
status: draft
created: "2026-12-23"
updated: "2026-12-23"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ./probe/main.go
---

# ADR: Landlock is best-effort in v1, with one startup warning

## Status

Proposed, 2026-12-23. Waiting for the author's acceptance. The author has made the choices it records (2026-12-23): best-effort with one startup warning, fail closed on a half-working Landlock, no config setting, raw syscalls, and narrower rules inside `/config`. It answers the "Landlock: required, or best-effort with a startup warning" row of the architecture's deferred decisions and covers E01-REQ-04. The probe output below comes from a container on the author's Unraid 7 server: the development container the build ran in, not the probe image.

## Context

- [INV-01](../../../docs/security-invariants.md#inv-01--all-filesystem-access-goes-through-internalfsroot) makes `os.Root`, inside `internal/fsroot`, the boundary for every served file. Landlock is the second layer under it. This record does not change that: `os.Root` stays the main control whatever Landlock does.
- The [threat model](../threat-model.md) counts on Landlock for two rows. **T2** (symlink escape, pre-planted or raced): `os.Root` refuses to resolve outside the root, and Landlock is the second layer. **E2** (a bug in Shelf leads to host compromise): Landlock limits the process to the roots, the config and the state directory, checked by a self-test at startup.
- The threat model's risk decision "Landlock unavailable" already expects best-effort mode with a loud startup warning. A check on 2026-12-20 found Landlock unavailable inside a container on the target Unraid server (kernel 6.12.54). This record's probe, run on the author's Unraid 7 server, confirms it and finds the cause.
- The [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#structural-seed-and-operations) gives Shelf two kinds of mount: `/config` (read-write: `shelf.toml`, Tailscale state, the wasm compile cache, the audit log) and one `/data/{folder}` per named folder (read-only, or read-write for folders with modify access).
- v1 has one target: one container on Unraid 7. A rule that stops Shelf on that target stops v1.
- [INV-02](../../../docs/security-invariants.md#inv-02--no-process-execution) forbids starting programs, so the probe and Shelf make the Landlock calls themselves. [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified) means no new dependency without a record; the probe uses the standard library only.

## Decision drivers

1. Shelf must start and serve on its only v1 target, Unraid 7, whose kernel the probe finds built without Landlock.
2. `os.Root` is the boundary (INV-01). Landlock adds depth where the kernel has it; its absence must never be silent.
3. A Landlock that is present but does not hold must not pass as working. Fail closed on a half-working sandbox.
4. The rule set allows the named folders and `/config`, nothing else, with view-only folders read-only (E01-REQ-04). Inside `/config`, Shelf may not rewrite its own access rules or reach Tailscale's state.
5. No dependency and no exec: raw syscalls from the standard library, as the probe shows they suffice.

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Best-effort: enforce where available, one startup warning where not** | Shelf runs on the v1 target. Kernels with Landlock get the second layer with no setting. The warning tells the operator `os.Root` is the only boundary | On Unraid 7 today there is no second layer. T2 and E2 rest on `os.Root`, the unprivileged user and the container |
| B. Required: refuse to start without Landlock | Every running Shelf has both layers | Shelf never starts on Unraid 7, its only v1 target. The author would have to build a custom kernel |
| C. Config knob: `landlock = "required" \| "best-effort" \| "off"` | The operator picks | Adds a safety key that can fail open, and an `off` that weakens T2 and E2 by choice. Nothing in v1 needs it |

## Decision

We will make **Landlock best-effort in v1, with one startup warning when it is unavailable** (option A). Required (option B) would stop Shelf on its only v1 target. There is no config setting in v1 (option C is not taken). The author chose all three on 2026-12-23.

Best-effort covers only "the kernel cannot give Landlock". When the kernel reports Landlock but the restriction fails, or the self-test shows it does not hold, Shelf refuses to start (the author's choice, 2026-12-23).

Shelf makes the Landlock calls as raw syscalls with a few local constants, as the probe does. It does not add `golang.org/x/sys`, which would need its own INV-15 record (the author's choice, 2026-12-23).

### Rule set

Shelf applies one Landlock rule set, file-system rights only. Rules are `LANDLOCK_RULE_PATH_BENEATH`, on a directory or, for `shelf.toml`, on the file itself. A rule on a file may carry only the rights that apply to files (`READ_FILE`, `WRITE_FILE`, `TRUNCATE`, `EXECUTE`, `IOCTL_DEV`); any other right makes the kernel answer `EINVAL`, which the startup table treats as half-working.

| Path | When | Rights allowed beneath it |
|---|---|---|
| Each named folder's configured path (`/data/{folder}`) with view-only access for everyone | Always | `READ_FILE`, `READ_DIR` |
| Each named folder's configured path with modify access for any group | Always | `READ_FILE`, `READ_DIR`, `WRITE_FILE`, `REMOVE_FILE`, `REMOVE_DIR`, `MAKE_REG`, `MAKE_DIR`; `REFER` from ABI 2; `TRUNCATE` from ABI 3 |
| `/config/shelf.toml` (a rule on the file itself) | Always | `READ_FILE` only. Shelf never writes its own config or access rules |
| Shelf's state directory under `/config` (for example `/config/state`: the audit log, the wasm compile cache, the thumbnail cache) | Always | The same read-write set as a modify folder |
| Tailscale's state, in its own subfolder of `/config` (for example `/config/tailscale`) | — | Nothing: no rule covers it |
| Anything else, including the rest of `/config` | — | Nothing |

- **Never allowed anywhere:** `EXECUTE`, `MAKE_SYM`, `MAKE_SOCK`, `MAKE_FIFO`, `MAKE_BLOCK`, `MAKE_CHAR`, `IOCTL_DEV` (ABI 5). Shelf runs no programs (INV-02); the wasm ffmpeg module runs in-process under wazero, not by exec.
- **Handled rights:** the rule set's `handled_access_fs` is every file-system right the running ABI knows, so any right not listed above is denied everywhere. Allowed rights are masked to the running ABI before `landlock_add_rule`.
- **A folder's rights are its ceiling.** A folder is read-write in Landlock if any group may modify it. Which user may do what inside it stays Shelf's authorization (INV-03); Landlock only stops the process going beyond the folder set.
- **Applied once,** after the config is loaded and checked and the folder roots are opened, before Shelf listens. It covers every thread (`syscall.AllThreadsSyscall`, which needs `CGO_ENABLED=0`; Shelf's build must set it, and stories 1.5 and 1.7 own the build) and sets `PR_SET_NO_NEW_PRIVS` first.
- **Anything else Shelf needs is opened before, or embedded.** Examples: time zone data through `time/tzdata`, and MIME types from Go's built-in table or loaded before the restriction. No file outside the table may be needed after the restriction. v1 makes no outbound connections. The Go resolver (`/etc/resolv.conf`, `/etc/hosts`, `/etc/nsswitch.conf`) and `crypto/x509` system roots (`/etc/ssl/certs`) read files lazily, so OIDC after v1 needs a read-only rule for them, or must load them before the restriction. That is a change to this record.
- **Out of v1:** network rules (ABI 4) and scope restrictions (ABI 6). The Tailscale daemon in the same container is a separate process and is not under Shelf's rule set.
- **ABI 1 note:** without `REFER`, ABI 1 refuses every rename or link into a different directory, with `EXDEV`. That includes moves between subfolders of one named folder, and a move to trash (INV-12) unless the trash is in the same directory. Only renames within one directory work. E04 must report `EXDEV` as a clear error, not work around it.
- **Trash location (for E04):** the trash location is still deferred. It must sit inside a named folder or Shelf's state directory, or the "nothing else" rule set denies it on every ABI.
- **Why `/config` is split:** read-write over all of `/config` would let a bug in Shelf rewrite its own access rules in `shelf.toml`, or read or replace Tailscale's node key, which weakens E2. So `/config` gets three parts: `shelf.toml` read-only, Shelf's state directory read-write, and Tailscale's state in its own subfolder that Shelf cannot reach. This changes the architecture's mount layout, which puts `shelf.toml`, Tailscale state, the wasm compile cache and the audit log straight in `/config`. On acceptance, the spine's mounts table and `state` row need an amendment naming the subfolders. Story 1.7 fixes the exact names in the container layout, and Shelf writes nothing directly in `/config`.
- **Settings Shelf writes:** if Shelf ever gains settings a user changes in the app, they live in a separate file under Shelf's state directory. They never go in `shelf.toml` and never change the access rules, which only the operator edits.

### Startup behaviour per probe result

Story 1.8 builds this self-test in `internal/fsroot`. Each line is logged once, at startup.

| Probe result | What Shelf logs | What Shelf does |
|---|---|---|
| **Enforced:** ABI version returned, rule set applied, and the self-test read is refused with `EACCES`. The self-test target is a path outside every rule that Shelf confirmed readable just before the restriction, such as its own binary through `/proc/self/exe`, as the probe does; a missing target would give `ENOENT` and stop a working Landlock | INFO `landlock enforced` with the ABI version and the number of rules | Serves |
| **Unavailable, `ENOSYS`:** no Landlock syscalls (kernel built without `CONFIG_SECURITY_LANDLOCK`, or a seccomp filter answering `ENOSYS`) | One WARN `landlock unavailable` naming the reason and saying `os.Root` is the only filesystem boundary | Serves |
| **Unavailable, `EOPNOTSUPP`:** built in but not enabled at boot | The same WARN, with that reason | Serves |
| **Unavailable, `EPERM`:** a seccomp filter refused the syscall | The same WARN, with that reason | Serves |
| **Half-working:** ABI returned, but creating the rule set, adding a rule, `PR_SET_NO_NEW_PRIVS` or `landlock_restrict_self` fails | ERROR naming the step and the errno | Refuses to start |
| **Not enforced:** restriction reported success, but the self-test read of that same target succeeds or fails with anything but `EACCES` | ERROR `landlock not enforced` with what the read returned | Refuses to start |
| **Any other errno** from the ABI query | ERROR naming the errno and its number | Refuses to start: Shelf cannot tell what the kernel means |

No log line prints a file path from a request or any secret (INV-14). The paths in the INFO and ERROR lines are configured folder paths.

## Evidence

### Probe

The probe is in [`probe/`](./probe/): `main.go`, `main_test.go`, its own `go.mod` (`module landlockprobe`, `go 1.25`, no `require`) and a `Dockerfile` (built on `golang:1.25-alpine`, runs from `scratch`). It is standard library only and starts no program: it calls `landlock_create_ruleset` (444) and `landlock_restrict_self` (446) as raw syscalls. It reports the kernel, uid and gid, `NoNewPrivs`, the seccomp mode, the LSM list, the Landlock symbols in `/proc/kallsyms`, the Landlock ABI or the reason it is unavailable, and, where available, whether a rule set handling file reads is enforced. Exit status: 0 enforced, 1 unavailable (`ENOSYS`, `EOPNOTSUPP` or `EPERM`), 2 available but not enforced, 3 any other errno from the ABI query. These match the startup table's rows.

The `kernel_symbols` line tells "built without Landlock" from "blocked by seccomp". Without `CONFIG_SECURITY_LANDLOCK` the kernel lists only the syscalls' weak (`W`) "not implemented" stubs; a kernel built with it also lists strong Landlock symbols.

### Output from the author's Unraid 7 server (kernel 6.12.54, inside a container)

The author confirmed on 2026-12-23 that this host is their Unraid 7 server. The probe ran as a binary inside the development container the build ran in, under that container's seccomp filter. The probe image (`probe/Dockerfile`) has not been built or run yet. The container setup does not change the result: the kernel has no Landlock code. Verbatim output of `CGO_ENABLED=0 go build -o ../../../../bin/landlock-probe . && ../../../../bin/landlock-probe; echo exit=$?`, run in `probe/` on 2026-12-23 with Go 1.27.5:

```text
landlock-probe 1
kernel: 6.12.54-Unraid (x86_64)
uid: 99 gid: 100
no_new_privs: 1
seccomp: 2 (filter)
lsm: unreadable: no such file or directory
kernel_symbols: 12 weak syscall stubs, no Landlock code: the kernel is built without Landlock
abi: unavailable
reason: the kernel has no Landlock syscalls (built without CONFIG_SECURITY_LANDLOCK), or a seccomp filter answers ENOSYS for them (ENOSYS, errno 38)
result: unavailable
exit=1
```

Reading it: the syscall answers `ENOSYS`, and `/proc/kallsyms` lists only 12 weak Landlock syscall stubs and no Landlock code. So the kernel itself is built without `CONFIG_SECURITY_LANDLOCK`; the container's seccomp filter is not the cause. This agrees with the threat model's 2026-12-20 check. A different container setup on the same kernel cannot turn Landlock on.

The "available" path (exit 0 or 2) and the error path (exit 3: an ABI-query errno other than `ENOSYS`, `EOPNOTSUPP` or `EPERM`, which Shelf treats as refuse to start) are untested. This kernel has no Landlock and the author has no kernel with it to test on. The table tests in `main_test.go` cover the errno-to-reason mapping and the symbol classification. Story 1.8's tests cover the available rows where a kernel with Landlock is available, and a fake syscall layer covers the rest.

### Re-running the probe

On the Unraid 7 server, from a checkout of this repo, for example after an Unraid update changes the kernel:

```sh
docker build -t shelf-landlock-probe _bmad-output/initiative-shelf-v1/decision-record-landlock/probe
docker run --rm --user 99:100 shelf-landlock-probe; echo exit=$?
```

The base image is a tag, not a digest. That is enough for a probe that builds no release. If it reports `result: available`, Shelf will enforce the rule set on its next start with no change to this record; add the new output here with its date.

## Consequences

- **Easier:** Shelf runs on Unraid 7 with no Landlock setting, and gets the second layer on any kernel that has it.
- **Harder:** story 1.8 writes about 100 lines of raw-syscall code (`landlock_create_ruleset`, `landlock_add_rule`, `landlock_restrict_self`, the `landlock_path_beneath_attr` layout) and a self-test, with no library to lean on.
- **Harder:** that code passes structs to the kernel through `unsafe.Pointer`, which `gosec` flags (G103), and INV-15 requires `gosec` to pass. Story 1.8 needs a narrow, commented `gosec` exclusion for the one Landlock syscall file in `internal/fsroot`, with the reason in the comment.
- **Cost we take on:** on Unraid 7 today, T2 and E2 rest on `os.Root`, the unprivileged user, the container and mounting only the folders Shelf serves. The startup warning says so.
- **The `/config` split needs file ownership on Unraid (story 1.7):** with no Landlock on this kernel, only file ownership can keep Shelf from rewriting `shelf.toml` or reaching Tailscale's state.
  - **`shelf.toml`:** owned by a user other than Shelf's, for example root, with mode 0644. Shelf can read it and cannot write it or chmod it. E01-REQ-42 already refuses a group- or world-writable file, but nothing yet refuses a file Shelf's own uid owns. Recommended: Shelf logs a startup WARN when `shelf.toml` is owned by its effective uid. Whether that should refuse to start instead is an open question for the author.
  - **Tailscale's state:** separating it by ownership needs `tailscaled` and Shelf to run as different uids. A container started with `--user 99:100`, as Unraid templates usually are, cannot do that. The init would have to start with the right to change uid and then drop it, and AD-2 runs everything unprivileged. That is open for story 1.7 and the author. Until it is settled, on this kernel Shelf's uid can read Tailscale's state, and this record does not claim otherwise.
- **Risk:** best-effort could hide a broken Landlock as "unavailable". The fail-closed rows above narrow that to kernels that answer `ENOSYS`, `EOPNOTSUPP` or `EPERM`. Shelf, unlike the probe, does not read `/proc/kallsyms`, so it cannot tell a kernel without Landlock from a seccomp filter answering `ENOSYS`; the warning names both.
- **Risk:** later Go releases or kernels may change thread or ABI behaviour. The self-test catches a restriction that does not hold.
- **Later:** a wider release (after OIDC) may want Landlock required on kernels that have it. That is a new record, not a change to v1.
- **Later, INV-14:** INV-14 refuses a config holding secrets that is group- or world-readable. If Shelf does not own `shelf.toml`, it reads it only through those bits. When the first secret arrives (OIDC), the secret goes in a separate file Shelf may read (for example under its state directory, or a secrets mount), or the ownership rule is revisited.

## Confirmation

- Story 1.8's startup tests cover each row of the startup table: enforced, each unavailable errno, a failing restriction step and a restriction that does not hold. Rows that need a kernel with Landlock run where one is available; the others use a fake syscall layer.
- The self-test runs on every start (E01-REQ-27), and its INFO or WARN line is in every startup log.
- `depguard` and `forbidigo` keep `os/exec` and the exec-family calls out (INV-02); the probe has none (`grep -rnE 'os/exec|StartProcess|ForkExec|syscall\.Exec' probe` finds nothing).

## Answers from the author (2026-12-23)

1. **Host:** the build host is the author's Unraid 7 server.
2. **Best-effort or required:** best-effort, with one startup warning.
3. **Half-working Landlock:** refuse to start.
4. **Config setting:** none in v1.
5. **Kernel with Landlock:** the author has none to test on. The available path stays untested here, and story 1.8's tests cover it where they can.
6. **`golang.org/x/sys`:** not added. Raw syscalls.
7. **`/config`:** the narrower rules above. `shelf.toml` is read-only to Shelf, Shelf writes only its state directory, and Tailscale's state sits in its own subfolder out of Shelf's reach.

## Still open for the author

1. **`shelf.toml` owned by Shelf's uid:** WARN at startup (recommended), or refuse to start?
2. **Separating Tailscale's state by uid:** start the init with the right to change uid, so `tailscaled` and Shelf get different uids, or accept that on this kernel Shelf's uid can read Tailscale's state? Story 1.7 checks what is feasible on Unraid.

## Links

- Second layer under [INV-01](../../../docs/security-invariants.md#inv-01--all-filesystem-access-goes-through-internalfsroot); keeps [INV-02](../../../docs/security-invariants.md#inv-02--no-process-execution) and [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified).
- Threat rows T2 and E2, and the risk decision "Landlock unavailable", in the [threat model](../threat-model.md).
- Mounts and deferred decisions in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- Format follows the [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md).
