---
title: 'Landlock probe and ADR: required or best-effort'
type: chore
ticket: '3'
created: '2026-12-23'
status: built
baseline_revision: '60789812f4c8e6cd8b1f3fb6a1e6bbfc7af389d3'
route: full
route_source: auto
risk: medium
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
warnings: [oversized]
deferred: []
---

<intent-contract>

## Intent

**Traces:** E01-REQ-04, INV-01, INV-02, INV-15

**Problem:** The architecture defers whether Shelf requires Landlock or runs best-effort until Landlock is tested on the author's Unraid kernel. No probe and no ADR exist.

**Approach:** A standalone, dependency-free Go probe (raw syscalls, no exec) reports the kernel, the Landlock ABI or the reason it is unavailable, and whether a rule set is enforced. An ADR in the accepted ADRs' format records the probe output, the decision, the rule set and the startup behaviour per probe result, left as Proposed for the author.

## Boundaries & Constraints

**Always:** INV-01 — `os.Root` stays the main control whatever Landlock does. INV-02 — the probe starts no program (no `os/exec`, `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec`). INV-15 — the probe adds no dependency: standard library only, its own `go.mod` inside the ADR folder, none in the repo root. Probe output is labelled "from the build host (Unraid kernel 6.12.54, inside a container)", not as the author's server.

**Never:** Write "accepted" or `status: final` in the ADR; edit ticket files; build Shelf's startup self-test or `internal/fsroot` (story 1.8); add `golang.org/x/sys` (raise it as an open question instead).

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-04 | Landlock unavailable | Build host, kernel built without Landlock | `abi: unavailable`, `reason:` naming ENOSYS, `kernel_symbols:` saying built without Landlock, exit 1 | No panic; probe still prints kernel, uid, seccomp |
| E01-REQ-04 | Landlock available | Kernel with Landlock | `abi: N`, enforcement check refuses a read with EACCES, exit 0 | Exit 2 when restriction is not enforced |
| E01-REQ-04 | Errno mapping | ENOSYS, EOPNOTSUPP, EPERM, other | Distinct reason text per errno | Unknown errno named with its number |
| E01-REQ-04 | Symbol classification | kallsyms lines: only W stubs / some T / none | "built without" / "built with" / "no symbols" | Unreadable kallsyms reported, not fatal |
| INV-02 | No exec | Probe source | No exec-family import or call | — |

</intent-contract>

## Code Map

- `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/main.go` -- probe, already written during planning (needed to know the outcome). Raw syscalls 444/446, `syscall.AllThreadsSyscall` for `prctl(NO_NEW_PRIVS)` and `landlock_restrict_self`; CGO_ENABLED=0 required.
- `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/go.mod` -- `module landlockprobe`, `go 1.25`, no `require`.
- `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/Dockerfile` -- golang:1.25-alpine build, `scratch` runtime.
- `_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md` -- format to copy: frontmatter, Status, Context, Decision drivers, Options considered, Decision, Evidence, Consequences, Confirmation, Links.
- `_bmad-output/initiative-shelf-v1/threat-model.md` rows T2, E2 and the "Landlock unavailable" risk decision; spine deferred-decision table and mounts table (`/config` rw, `/data/{folder}` ro or rw).

## Tasks & Acceptance

**Execution:**
- [x] `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/main.go` -- split the kallsyms classification into a pure function over symbol lines so it can be tested -- testability.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-landlock/probe/main_test.go` -- table tests for errno→reason mapping and symbol classification -- matrix rows 3 and 4.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md` -- write the ADR per Design Notes, with the verbatim probe output from this host -- E01-REQ-04.

**Acceptance Criteria:**
- E01-REQ-04: The ADR shall state the decision (required or best-effort with a startup warning) and the reasons.
- E01-REQ-04: The ADR shall list the rule set: each named folder (view-only read-only; modify read-write), `/config`, and nothing else.
- E01-REQ-04: The ADR shall state what Shelf logs and does at startup for each probe result.
- E01-REQ-04: The ADR shall carry the build-host probe output, say it is not yet confirmed as the author's server, and give the exact command the author runs there.
- The ADR shall have frontmatter `status: draft` and a Status section saying Proposed.

## Implementation Notes

- The probe (`main.go`, `go.mod`, `Dockerfile`) was written in the main session during planning, because the decision depended on its result. The implementing subagent then split the kallsyms classification out, added `main_test.go`, and wrote the ADR.
- Surprise: `/proc/kallsyms` on the build host lists only 12 weak (`W`) Landlock syscall stubs. So the kernel is built without Landlock, and Docker's seccomp is not the cause. The probe reports this on its `kernel_symbols` line.
- The Dockerfile has not been built here, because Docker was not tried in this environment. The "available" path (exit 0 or 2) has not run, because this kernel has no Landlock.
- The probe has its own `go.mod` in the ADR folder. There is no `go.mod` at the repo root.

## Plan Change Log

## Review Triage Log

### 2026-12-23 — Review pass
- verdicts: 10 findings (9 from the quick lens, 1 from the main session) — high 0, medium 3, low 6, false 0, maybe-false 0; 1 of the low findings rejected (plan-file only)
- findings:
  - `[medium]` `[patch]` The startup table does not say which path the self-test reads, so a missing target gives ENOENT and a working Landlock refuses to start — the ADR now requires a target outside every rule that was confirmed readable just before the restriction (for example `/proc/self/exe`).
  - `[low]` `[patch]` The ABI 1 note understated the limit, which covers renames within a folder and moves to trash, and the trash location could fall outside the rule set — reworded, and a trash-location bullet added for E04.
  - `[medium]` `[patch]` `/config` read-write also covers `shelf.toml` and Tailscale's node key, which weakens E2 — added a trade-off note, a narrower option and open question 7. The decision keeps `/config` as the story says.
  - `[low]` `[patch]` Context bullet 3 contradicted the label saying the host is unconfirmed — reworded so it is attributed to the threat model and marked unconfirmed.
  - `[low]` `[patch]` gosec G103 on `unsafe.Pointer` is not mentioned — added a Consequences bullet: story 1.8 needs a narrow gosec exclusion.
  - `[medium]` `[patch]` `kernelSymbols` duplicated the split logic, so the code that runs was untested — `classifySymbols(read func)` is now the only splitter, with tests for chunk-boundary splitting and read errors.
  - `[low]` `[patch]` `errnoName` printed "errno 4000, errno 4000" — fixed, and the test now checks exact strings.
  - `[low]` `[patch]` `lsm()` guessed the cause and dropped the errno — it now prints the real error or `empty`. The ADR output was rerun and replaced.
  - `[low]` `[reject]` The plan's checkboxes and Implementation Notes were empty — this is about the plan file only and names no defect in the code. Finalize fills them in.
  - `[low]` `[patch]` (main session) The ADR said "Shelf's static build already sets CGO_ENABLED=0" about a build that does not exist yet — reworded to "must set".

## Design Notes

Evidence so far: on the build host the probe reports ENOSYS, and `/proc/kallsyms` lists only 12 weak (`W`) Landlock syscall stubs and no Landlock code, so the kernel itself lacks `CONFIG_SECURITY_LANDLOCK`; Docker's seccomp profile is not the cause. The threat model's 2026-12-20 check agrees.

ADR content:
- **Decision:** best-effort with one startup warning. Required would stop Shelf on its only v1 target.
- **Rule set (fs only):** view-only folder `READ_FILE|READ_DIR`; modify folder and `/config` add `WRITE_FILE, REMOVE_FILE, REMOVE_DIR, MAKE_REG, MAKE_DIR`, `REFER` (ABI 2), `TRUNCATE` (ABI 3). Never `EXECUTE`, `MAKE_SYM`, `MAKE_SOCK/FIFO/BLOCK/CHAR`, `IOCTL_DEV`. Handled rights = every fs right the running ABI knows, so anything unlisted is denied. Applied once, after config load and before serving; anything else Shelf needs is opened before or embedded (e.g. `time/tzdata`). Network rules (ABI 4) out of v1.
- **Startup per result:** enforced → info log with ABI, serve. Unavailable (ENOSYS / EOPNOTSUPP / EPERM) → one WARN naming the reason and that `os.Root` is the only boundary, serve. Available but restriction fails or the self-test read outside succeeds → refuse to start (recommended; author decides).
- **Author questions:** confirm host or run probe; best-effort vs required; fail-closed on half-working Landlock; no config knob in v1 (recommended); run the probe once on a dev machine with Landlock (the available path is untested here).

## Verification

**Commands:**
- `cd _bmad-output/initiative-shelf-v1/decision-record-landlock/probe && gofmt -l . && go vet . && CGO_ENABLED=0 go test ./...` -- expected: no gofmt output, vet clean, tests pass.
- `CGO_ENABLED=0 go build -o ../../../../bin/landlock-probe . && ../../../../bin/landlock-probe; echo exit=$?` -- expected on this host: `result: unavailable`, `exit=1`.
- `grep -rnE 'os/exec|StartProcess|ForkExec|syscall\.Exec' _bmad-output/initiative-shelf-v1/decision-record-landlock/probe` -- expected: no match.
- `test ! -e go.mod` (repo root) -- expected: success.

## Auto Run Result

Status: built

- **Summary:** a stdlib-only Landlock probe (no exec, no deps), plus a Proposed ADR. The ADR picks best-effort with one startup WARN, refuses to start when Landlock is half-working (recommended), sets the rule set (named folders, `/config`, nothing else) and gives startup behaviour for each probe result.
- **Files:**
  - `decision-record-landlock/decision-record-landlock.md`: the ADR.
  - `probe/main.go`: the probe.
  - `probe/main_test.go`: errno and symbol tests.
  - `probe/go.mod`: standalone module.
  - `probe/Dockerfile`: the probe image.
- **Review:** 9 patches applied (3 medium, 6 low including one main-session finding). Nothing deferred. 1 rejected, the plan-file-only finding.
- **Follow-up review recommended: true.** Two or more medium findings were patched. The risk not yet checked: the reworded rule set, startup table and `/config` trade-off have not been reviewed again since the patch.
- **Verification:**
  - `gofmt -l`: clean. `go vet`: clean. `CGO_ENABLED=0 go test`: ok.
  - The probe on the build host printed `result: unavailable` with ENOSYS and exited 1. That output matches the ADR.
  - The exec grep found nothing. There is no root `go.mod`.
- **Residual risks:**
  - No output yet from the author's Unraid 7 server.
  - The Dockerfile was not built.
  - The available or enforce path has not run on a kernel with Landlock.
  - The author has not accepted the ADR.

