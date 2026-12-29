---
title: 'Refuse mounts that expose the config directory, and log every nested-folder warning (A3)'
type: bugfix
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: 'e11fc71a7ec7de49641444bb43ef1302828343ac'
route: 'full'
route_source: 'auto'
risk: 'medium'
review: 'thorough'
review_source: 'pinned'
lenses_ran: ['blind-hunter', 'edge-case-hunter', 'verification-gap', 'intent-alignment']
review_loop_iteration: 0
context: ['docs/security-invariants.md', 'docs/config.md', 'docs/install.md']
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** A folder mounted from the directory above Shelf's appdata, or from one below it such as `tailscale/`, starts without complaint and serves the access rules, the audit log or Tailscale's key (F8). The private-folder check compares directories only, while the nested-folder check beside it also compares mount sources. Separately, a "view" warning about two nested folders hides a "modify" one about the same pair (F9).

**Approach:** Give the private-folder check the comparison that the nested-folder check already has: where each directory is on its filesystem, whatever it is mounted as. Log each nested-folder warning on its own line.

**Success signal:** With `/config` mounted from `appdata/shelf`, Shelf refuses to start when a folder is mounted from `appdata` or from `appdata/shelf/tailscale`. The install layout and the dev stack start as before.

## Boundaries & Constraints

**Always:**
- INV-11: the check fails closed. If Shelf cannot work out where a directory is mounted from, it refuses to start.
- INV-14: no message holds a path or a folder name.
- INV-01: all file access stays in `internal/fsroot`, on the operator's paths only.
- Everything refused today is still refused. One bad folder gives one problem line.

**Never:**
- Two views of one disk (`/mnt/cache` or `/mnt/diskN` against `/mnt/user`): the kernel shows them as different filesystems.
- Mounts deeper inside a served folder, or separate mounts below `/config` other than `state`. The threat model accepts the first; the docs state both limits.
- Refusing to start over nested folders; a change to `authz.Grants`; a new dependency or config key.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| F8 | Folder mounted from a directory above a private one | sources `/appdata` and `/appdata/shelf`, one device | Refused | One problem for that folder, today's message |
| F8 | Folder mounted from below a private one | `/appdata/shelf/tailscale` | Refused | Same |
| F8 | Folder from the same source, or a subdirectory of a wider mount | `/appdata/shelf`; `/` mounted, folder path `…/appdata/shelf` | Refused | Same |
| F8 | State directory on its own mount | folder above, at or below its source | Refused | Same |
| F8 | Config file on its own mount (as in the dev stack) | folder's source holds the file | Refused | Same |
| F8 | Same, but the folder is beside the file | `dev/shelf.toml`, `dev/sample` | Accepted | None |
| F8 | Sibling, a name that is only alike, or the same path on another device | `/appdata/shelf-media` | Accepted | None |
| F8 | A mount is not in the mount table, or `/proc` cannot be read | any | Refused | One problem that says it cannot check |
| F9 | Someone may view, and someone may modify, only the outer folder | nested pair | Two WARN lines: view, then modify | None |
| F9 | Same with `read_only` | nested pair | One WARN: view | None |
| F9 | Only one of the two exceeds | nested pair | One WARN, as today | None |

</frozen-after-approval>

## Code Map

- `internal/fsroot/private.go` -- `openPrivate` returns O_PATH descriptors of the config file's directory, its link target's and the state directory; `overlaps` compares `lineage` both ways. This is what changes.
- `internal/fsroot/nested.go` -- reuse `place`, `inside`, `within`, `placeOf`, `findSource`, `readProc`. `placeOf` takes an `*os.Root`; the private side has only descriptors. `/proc/self/fd` and `/proc/self/fdinfo` work for O_PATH descriptors too (tried here).
- `internal/fsroot/fsroot.go` `Open` -- calls both, builds the problems; its comment lists mounts it cannot see. `folder` holds the open root.
- `cmd/shelf/run.go` `warnNested` -- the `switch` that stops at "view". `grants.Exceeds` needs no change.
- Tests: `internal/fsroot/nested_test.go` `TestNestedMounts` (mounts cannot be made here, so the table is written out), `internal/fsroot/fsroot_test.go` `TestOpenProblems`, `TestOpenStateElsewhere`, `TestOpenLinkedConfigFile`; `cmd/shelf/run_test.go` `TestWarnsOfNestedFolders`.
- `deploy/ci/check-image.sh` -- `check_ends` has the refused-start loop to copy. It needs Docker, so it runs in CI only. It is the only test with real mounts.
- Docs that state the old limits: `docs/config.md` (`[[folder]]` row), `docs/install.md` step 4.

## Tasks & Acceptance

**Execution:**
- [x] `internal/fsroot/nested.go`, `private.go`, `fsroot.go` -- compare folders with the private directories by `place`, both ways, and with the config file's own source one way; read the mount table once in `Open` -- F8
- [x] `cmd/shelf/run.go` -- one warning for each access that exceeds -- F9
- [x] `internal/fsroot/*_test.go`, `cmd/shelf/run_test.go` -- a test for every matrix row; the mount rows from a written-out table
- [x] `deploy/ci/check-image.sh` -- the container refuses a folder mounted from above `/config`'s source, and one from its `tailscale/` -- proves the wiring with real mounts
- [x] `docs/config.md`, `docs/install.md`, the comments on `Open` and `Nested` -- what is now refused, and what still is not

**Acceptance Criteria:**
- WHEN Shelf starts with the install layout or the dev stack, it shall start without a new warning or error.
- INV-14: IF a folder is refused, THEN no log line shall contain its path or name.
- Threat I1: WHEN the source comparison is removed from the private-folder check, a test that runs without Docker shall fail.

## Implementation Notes

- `Open` opens every folder first and reads the mount table after that, because opening a directory can mount it. Problems are then sorted back into folder order.
- The config file's own source is always compared, not only if it is a mount: where it is not one, its directory already gives the same answer.
- `openWith` is `Open` with the mount table's name, so a test can feed `Open` a written-out table (`TestOpenComparesMounts`).
- `check-image.sh`: the new checks use a volume as the appdata, with `/config` from `shelf/` in it. They have not run yet: no Docker here.

## Plan Change Log

## Review Triage Log

**Pass 1, thorough (2026-12-29):** 0 high, 4 medium, 13 low, 2 false, 0 maybe-false. BH is the blind hunter, EC the edge-case hunter, VG the verification-gap reviewer, IA the intent auditor.

| Finding | Verdict | Route | Evidence and action |
|---|---|---|---|
| VG: no test pins the directory-tree half of the comparison | medium | patch | Real: tests use one mount, so the source half gives the same answer. A link to `/` in the container depends on the tree half. Test added |
| EC: Unicode whitespace in a mount path stops startup | medium | patch | Real: `strings.Fields` splits on it and the kernel does not escape it. Now splits on the ASCII space, with a test row |
| EC (claim): a harmless sibling is not always accepted | medium | patch | As above, and the NFS row below |
| BH: the same, whitespace in a mount path | medium | patch | As above |
| BH: no test that `Nested` gets its sources through `Open` | low | patch | Real: a lost `folder.at` source would pass. Case added |
| EC: two directories of one NFS mount look the same | low | patch (docs) | Real: `nfs_show_path` in Linux 6.12 always prints `/`. It fails closed, and Unraid's shares are local, so the docs state the limit |
| EC: a folder above, on another filesystem, is not noticed | low | patch (docs) | Real, and within the accepted limit on mounts deeper inside a folder. `install.md` promised too much; reworded |
| BH: the "cannot check" message names only the config directory | low | patch | Real: it also covers the state directory and the config file. Reworded |
| BH: the `[[folder]]` row in `config.md` is too dense | low | patch | Real. The overlap rules now have their own paragraph |
| BH: the docs do not name the `/proc` requirement | low | patch (docs) | Real. Added to that paragraph |
| BH: the refusal names the config directory for the other cases too | low | reject | Real, but the approved matrix asks for today's message, which already covered a state directory elsewhere. `config.md` lists every case |
| BH: links in the middle of a chain to the config file are not covered | low | reject | Real and older than this change. Such chains are rare, and covering them needs a link resolver |
| BH: the state directory and config file have no refusal test with real mounts | low | reject | Real. The table tests cover both, and more container cases need new script parameters |
| BH: `TestOpenComparesMounts` covers only the config directory | low | reject | Real for that test, but `TestOpenStateElsewhere`, `TestPrivateConfigFile` and `TestPrivateMounts` fail if either is dropped |
| BH: the threat model does not record this control | low | reject | Real, but the retrospective gives the threat model's update to action A10 |
| BH: the real-mount check has no accepted case | false | reject | The script's normal start mounts `/config` and the media folder from two volumes, which are siblings on one filesystem |
| IA: the dev-stack check does not look for a new warning | low | reject | Real: it checks for errors only. The one warning that could be new needs nested folders, and the dev config has none |
| IA: no test for "cannot open the config file" in `openPrivate` | low | reject | Real. It needs the file to vanish between two calls, and it fails closed |
| IA: without `/proc`, Shelf refuses even with no folders | false | reject | Intended: the approved rule is to fail closed |

IA files no defects otherwise. It found no matrix row that the code contradicts.

## Design Notes

- One comparison for both checks. The two ways of finding overlaps are what caused F8, so `overlaps` should become a use of `place`, not a second copy of it.
- `Open` can keep each folder's `place` for `Nested` to use. `Nested` then reads nothing and cannot fail, and `warnNested` loses its error branch.
- The config file's own source matters only if the file is a mount itself. Otherwise its directory already covers it.
- Failing closed adds one new requirement: `/proc` must be readable at start. It always is in the container.

## Verification

**Commands:**
- `go vet ./... && go test ./...` -- expected: pass
- `TMPDIR=<new directory on /data> go test -count=5 ./internal/fsroot ./cmd/shelf` -- expected: pass
- `shellcheck deploy/ci/check-image.sh` -- expected: clean
- `golangci-lint`, `check-image.sh` and `check-dev-stack.sh` -- expected: pass in CI

**Manual checks:**
- Run the built binary with a config on this server's real mounts: a good folder starts, one that holds the config's directory is refused.
