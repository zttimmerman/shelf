---
title: 'Refuse a config that would refuse everyone, and warn of a replaceable one (A2)'
type: bugfix
ticket: ''
created: '2026-12-29'
status: built
baseline_revision: 'abe65f80510ee3d911ccb375a45a96f93af5d1f6'
route: 'full'
route_source: 'auto'
risk: 'medium'
review: 'thorough'
review_source: 'pinned'
lenses_ran: ['blind-hunter', 'edge-case-hunter', 'verification-gap', 'intent-alignment']
review_loop_iteration: 0
context: ['docs/security-invariants.md', 'docs/config.md']
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Problem:** Two config mistakes let Shelf start and then refuse everyone, with no log line that names the setting (F2): a `trusted_proxies` without `127.0.0.1`, the only address Serve connects from, and a login written in a form Serve never sends. Separately, Shelf checks who owns `shelf.toml` but not whether its own user can swap the file through its directory (F7, threat E2).

**Approach:** Refuse the two F2 mistakes at startup, naming the key. Log a warning, and still start, when Shelf's user can replace the config file through its directory.

**Success signal:** `trusted_proxies = ["::1"]` and `zoë@example.com` each stop Shelf with one `ERROR` line that says what to write; the layout in `docs/install.md` starts with no `config warning`.

## Boundaries & Constraints

**Always:**
- INV-10: only loopback addresses are accepted, as today. `127.0.0.1` must be among them; others may be listed beside it.
- INV-11: checks fail closed, before a listener opens.
- INV-14: no message quotes a value from the file, so a login is named by its position. The config file's own path may appear, as it does today.
- INV-01: the directory check lives in `internal/config` and only looks at the operator's `-config` path.
- One mistake gives one problem line.

**Never:** decoding or normalizing a login at sign-in (two logins could become one); changing `internal/identity`; refusing to start over the directory; a new dependency or config key; F8, F9 or the document drift in F10.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| F2 | Only `::1`, or only `127.0.0.2` | `trusted_proxies` | Refused: must include `127.0.0.1` | One problem, `trusted_proxies` |
| F2 | `127.0.0.1` or `::ffff:127.0.0.1`, alone or with other loopback | same | Accepted | None |
| F2 | An entry that is not loopback, without `127.0.0.1` | `["10.0.0.5"]` | Refused for that entry only | One problem, as today |
| F2 | Login not plain ASCII | `zoë@example.com` | Refused: write it as Serve sends it | One problem, `groups`, with the login's position |
| F2 | Login encoded as Serve does, also in several words | `=?utf-8?q?zo=C3=AB@example.com?=` | Accepted | None |
| F2 | Login encoded another way | `UTF-8`, `?Q?`, `?b?`, `=c3`, no `?=`, invalid UTF-8, plain ASCII inside | Refused | As for not plain ASCII |
| F2 | Plain ASCII login with `_`, `=`, `?`, or no domain | `a_b=c?@x`, `alice@github` | Accepted | None |
| F7 | Shelf's user owns the directory, whatever its mode | uid equal | Starts | One WARN with the fix |
| F7 | Shelf's user can write the directory by group, others or ACL | access check passes | Starts | One WARN with the fix |
| F7 | Sticky directory, and neither it nor the entry is Shelf's | such as `/tmp` | Starts | No warning: the file cannot be replaced |
| F7 | Config file is a link | the target's directory is writable, the link's is not | Starts | One WARN naming the target's directory |
| F7 | Shelf runs as root | uid 0 | Starts | One WARN in all: do not run as root |
| F7 | Directory is root's, 0755 | the install layout | Starts | None |
| F7 | The check itself fails | stat error | Starts | One WARN: cannot check |

</frozen-after-approval>

## Code Map

- `internal/config/config.go` -- `validate`: the `TrustedProxies` loop and the `logins` loop. `Load`: ends with `ownerWarnings(path, st.Uid, euid)`; the new warnings join it. `cleanText` already refuses control characters and is shared with group and folder names, so leave it alone. `reason` drops the path from an error.
- `internal/identity/identity.go` `Login` -- accepts one printable-ASCII value, never decoded. The config rule must refuse what this refuses. Do not change it.
- Serve's encoder is `mime.QEncoding.Encode("utf-8", login)` (`encTailscaleHeaderValue` in Tailscale's `serve.go`; `deploy/dev/standin/main.go` `encode` copies it). It leaves printable ASCII alone.
- `internal/fsroot/private.go` `openPrivate` -- how a config file that is a link is treated; mirror the two directories (the link's and the target's).
- Lint lets `internal/config` itself use `os` file calls, `filepath.EvalSymlinks` and `syscall`; `mime` is standard library.
- Tests: `internal/config/config_test.go` (`TestParseRefuses` wants exactly one problem; `TestLoadOwner` counts warnings, and its temp directory now earns one), `cmd/shelf/run_test.go` `TestRefusesBadConfig`.
- `deploy/ci/check-image.sh` -- starts the image with the install layout; `logged PATTERN` searches its log. Needs Docker, so it runs in CI only.

## Tasks & Acceptance

**Execution:**
- [x] `internal/config/config.go` -- require `127.0.0.1` in `trusted_proxies`; refuse logins that Serve never sends -- F2
- [x] `internal/config/config.go` -- warn when Shelf's user can replace the config file through its directory -- F7
- [x] `internal/config/config_test.go` -- a test for every matrix row, and one that the encoded form of a login is what `identity` accepts
- [x] `cmd/shelf/run_test.go` -- `["::1"]` and a non-ASCII login in `TestRefusesBadConfig` -- proves the wiring and that no listener opens
- [x] `deploy/ci/check-image.sh` -- the install layout logs no `config warning` -- a false alarm there would teach people to ignore it
- [x] `docs/config.md`, `docs/install.md` -- the new rules, the warning and its fix; stop calling `::1` sufficient; point a non-ASCII login to its encoded form

**Acceptance Criteria:**
- WHEN any config sample in the repository is loaded, Shelf shall accept it as before.
- INV-14: IF a login or proxy is refused, THEN no log line shall contain it.

## Implementation Notes

- 2026-12-29: for uid 0, `ownerWarnings` now gives the one "do not run as root" warning whoever owns the file. Before, root was warned only about its own file.
- 2026-12-29: if Shelf's user owns both the file and its directory, each gets its own warning, because the fixes differ.
- 2026-12-29: the built binary was run by hand: `["::1"]` and a non-ASCII login each gave one `ERROR` line and exit code 1, and a directory that Shelf's user owns gave the warning.

## Plan Change Log

## Review Triage Log

**Pass 1, thorough (2026-12-29):** 0 high, 4 medium, 19 low, 4 false, 0 maybe-false. BH is the blind hunter, EC the edge-case hunter, VG the verification-gap reviewer, IA the intent auditor.

| Finding | Verdict | Route | Evidence and action |
|---|---|---|---|
| VG: the rows with one bad proxy no longer prove the loopback check | medium | patch | Real: the must-include rule refuses them with the same key, so a looser loopback check (INV-10) would pass. The bad entries now stand beside `127.0.0.1`, and two rows check which entry is named |
| VG: the INV-14 row for proxies can never fail, and no test reads the new message | medium | patch | Real: its marker was only in a comment. Replaced by a check that the message names `127.0.0.1` and not the refused value |
| VG: no test of the directory warning with a relative `-config` | medium | patch | Real: without `filepath.Abs` the logged fix would be `chown root .`, run as root. Test added |
| BH: the login message gives the wrong fix for some refused forms | medium | patch | Real: plain ASCII inside an encoded word must be written plainly. Reworded for every form |
| BH: `deploy/unraid/shelf.toml` contradicts the new rules | low | patch | Real: following its login comment with a non-ASCII login now stops Shelf. Comment corrected |
| VG: the same sample comment | low | patch | As above |
| BH: the docs present extra proxies as harmless | low | patch | Real, and the sample says never to add one. The docs now say to list only `127.0.0.1` |
| BH: "move the config file" leaves out `state/` | low | patch | Real: Shelf looks for `state` beside the file. Docs corrected |
| BH: links in the middle of a chain are not checked | low | patch (docs) | Real. A chain of links to a config is rare and walking it needs a resolver, so the docs state the limit |
| EC: the same, middle links | low | patch (docs) | As above |
| VG: the same, middle links | low | patch (docs) | As above |
| EC: `..` after a linked directory in `-config` | low | reject | Real: `filepath.Abs` cleans the text, as `exposed` already does. Nobody meets it in everyday use, and the fix adds a second resolution |
| EC: paths are not quoted for the shell | low | reject | Real for a config path with a space. The container's path is `/config`, the older messages do the same, and quoting adds a helper. The operator sees the space before pasting |
| BH: the same, quoting | low | reject | As above |
| EC: a read-only mount owned by Shelf's user warns | low | reject | Real, but the matrix asks for a warning whatever the mode, the file-owner warning does the same, and the owner is still worth fixing on the host |
| BH: the same, read-only mount | low | reject | As above |
| EC: `access` uses the real uid | low | reject | True only for a setuid or setgid binary, which Shelf never is |
| BH: the same, real uid | low | reject | As above |
| VG: the same, real uid | low | reject | As above |
| BH: the login message does not say which group | low | reject | Real with several groups, and older than this change. INV-14 keeps the group name out, and the decoder keeps no position. The odd login is easy to spot in the file |
| BH: the logged `chmod 0755` can be too broad | low | reject | Real for a directory with other uses, which the docs cover. A narrower `go-w` would leave root's 0700 directory closed to Shelf |
| BH: a config with no groups refuses everyone silently | low | reject | The intent names two mistakes, `[groups]` is optional by contract, and an empty list is plain to see |
| BH: the new CI check passes if the log cannot be read | false | reject | The check just before it, `want_audit`, needs an audit line from the same `docker logs` |
| BH: write access by group or ACL is only simulated | low | reject | True. The code asks the kernel and never reads the mode, so what grants the access does not matter to it |
| BH: one bad login now stops Shelf for everyone | false | reject | Intended: INV-11 and the approved approach refuse it, and the log names the login's position |
| BH: the threat model does not list the new check | false | reject | The intent excludes F10's document drift. Action A10 owns the threat model |
| BH: the plan's logs are empty | false | reject | About this plan file, which this step fills in |

IA describes and files no defects. It found no matrix row that the code contradicts. Its test gaps are the VG rows above.

## Design Notes

- An encoded login is checked by decoding it and encoding it again: it is right only if that gives the same text. This applies only to a login that starts with `=?`. It would refuse a real account literally named that way, which no identity provider issues.
- The directory check asks the kernel (`access`) as well as comparing the owner, because mode bits miss ACLs, and an owner without write permission can give it to itself.
- Only the file's directory and its link target's are checked, not those above. In the container the one above is `/`, which is root's.

## Verification

**Commands:**
- `go vet ./... && go test ./...` -- expected: pass
- `TMPDIR=<new directory on /data> go test -count=5 ./internal/config` -- expected: pass
- `golangci-lint run -c .golangci.yml` -- expected: no issues (in CI if it is not installed here)
- `shellcheck deploy/ci/check-image.sh` -- expected: clean (in CI if it is not installed here)

**Manual checks:**
- Run the built binary with `["::1"]`, with a non-ASCII login, and from a directory it owns: read the log lines.
