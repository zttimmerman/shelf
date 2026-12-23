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
review_loop_iteration: 1
followup_review_recommended: false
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
- 2026-12-23: the author's answers were applied to the ADR (see the Plan Change Log). Notes for later tickets were not written with `tickets.py note`, because the orchestrator forbade edits to ticket files. Story 1.7 (file ownership for the `/config` split) and story 1.8 (the narrower rules) need them, so the orchestrator should relay them.
- The probe has its own `go.mod` in the ADR folder. There is no `go.mod` at the repo root.

## Plan Change Log

### 2026-12-23 — Author's answers
- **Trigger:** the author answered the ADR's open questions. This was not a review finding.
- **Amended in the ADR:**
  - The probe output is now labelled as from the author's Unraid 7 server, inside a container. The author confirmed the host. This supersedes the Always rule's "build host" labelling, which held only until the author confirmed it.
  - Recorded as the author's decisions: best-effort with one WARN, fail closed on a half-working Landlock, no config setting, raw syscalls.
  - `/config` is split. `shelf.toml` gets READ_FILE only, Shelf's state directory is read-write, and Tailscale's state in its own subfolder has no rule.
  - New consequences: story 1.7 enforces the split by file ownership, and any in-app settings go in a separate file under the state directory.
  - The available path stays untested; story 1.8 covers it.
- **Known-bad state avoided:** Shelf could have rewritten its own access rules or reached Tailscale's node key.
- **KEEP:** the probe, the startup table and the self-test target rule.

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

### 2026-12-23 — Follow-up review pass (after the author's answers, diff against main)
- verdicts: 11 findings — high 0, medium 5, low 6, false 0, maybe-false 0
- findings:
  - `[medium]` `[patch]` The output was labelled as the author's server, but it ran in the development container, not the probe image, and the dev-machine row was dropped — the ADR now says where it ran and that the image is unbuilt. The author has no Landlock kernel, so the dev-machine row stays untested (the author's answer).
  - `[low]` `[patch]` The plan's Always rule and acceptance criterion 4 contradict the ADR, and the plan carries stale text — the intent-contract is read-only, so the Plan Change Log records the supersession, and the Auto Run Result was rewritten.
  - `[medium]` `[patch]` The `/config` split changes the spine's mount layout without saying so — the ADR now says the spine's mounts table and `state` row need an amendment, and that Shelf writes nothing directly in `/config`.
  - `[medium]` `[patch]` "`tailscaled` and Shelf run as different users" is infeasible with `--user 99:100` and AD-2 — reworded: `shelf.toml` is owned by another user, and Tailscale-state separation by uid is open for story 1.7 and the author.
  - `[medium]` `[patch]` Nothing enforces "Shelf does not own `shelf.toml`" — recommended a startup WARN; WARN versus refuse is now an open question.
  - `[low]` `[patch]` Not owning `shelf.toml` conflicts with INV-14 once secrets arrive — a Later consequence says secrets go in a separate file Shelf may read.
  - `[low]` `[patch]` Lazily read resolver files and CA files are not listed — added; OIDC needs a change to the record.
  - `[low]` `[patch]` The file-rule rights constraint was not stated (EINVAL) — added to the rule-set intro.
  - `[medium]` `[patch]` The probe exited 1 ("unavailable") for errnos the ADR treats as refuse to start — the probe now exits 3 with `result: error`, through a new `unavailable()` function and `TestUnavailable`. Output on this host is unchanged.
  - `[low]` `[reject]` The reason test covers only one "other" errno — `reason()` returns one fixed text for every other errno, and `errnoName` already has exact-string tests. Adding more cases would not catch a real defect.
  - `[low]` `[reject]` The Dockerfile base image is unpinned — it is a diagnostic probe, not a release input. The ADR now says it is tag-based. Pinning a digest needs a registry lookup and buys little.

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

- **Summary:** a stdlib-only Landlock probe (no exec, no deps), plus a Proposed ADR. The author has made the ADR's choices but has not yet accepted it.
  - Best-effort, with one startup WARN.
  - Shelf refuses to start when Landlock is half-working or does not hold, and on an unexpected errno.
  - No config setting, and raw syscalls.
  - A narrower `/config`: `shelf.toml` read-only, Shelf's state directory read-write, Tailscale's state unreachable.
- **Files:**
  - `decision-record-landlock/decision-record-landlock.md`: the ADR.
  - `probe/main.go`: the probe; exit 0, 1, 2 or 3.
  - `probe/main_test.go`: errno, unavailable and symbol tests.
  - `probe/go.mod`: standalone module.
  - `probe/Dockerfile`: the probe image.
- **Review:** first pass, 9 patched and 1 rejected. Follow-up pass, 9 patched and 2 rejected (see the triage log). Nothing deferred.
- **Follow-up review recommended: false.** On a follow-up pass, only a patched `high` calls for another; none was high.
- **Verification:**
  - `gofmt`: clean. `go vet`: clean. `CGO_ENABLED=0 go test`: ok.
  - The probe on the author's Unraid 7 server, in the dev container, printed `result: unavailable` and exited 1. That matches the ADR.
  - The exec grep found nothing. There is no root `go.mod`.
- **Residual risks:**
  - The probe image has never been built or run.
  - The available path (exit 0 or 2) and the error path (exit 3) are untested.
  - Two questions are still open for the author: a Shelf-owned `shelf.toml` (WARN or refuse), and separating Tailscale's state by uid.
  - The spine's `/config` layout needs an amendment.
  - The author has not accepted the ADR.
