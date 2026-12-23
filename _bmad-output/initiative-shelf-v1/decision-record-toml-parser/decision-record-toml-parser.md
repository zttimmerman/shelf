---
title: "ADR: The config parser is go-toml v2.4.3"
template: decision-record
version: 1.0.0
status: draft
created: "2026-12-22"
updated: "2026-12-22"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
---

# ADR: The config parser is go-toml v2.4.3

## Status

Proposed, 2026-12-22. The author chose go-toml v2 on 2026-12-22; this record waits for the author to accept it. It is Shelf's first INV-15 dependency record and answers the TOML row of the architecture's deferred decisions. It covers E01-REQ-01.

## Context

- Shelf reads one config file, `/config/shelf.toml`. The [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#consistency-conventions) says unknown keys are an error. A misspelt key such as `read_onyl` must stop Shelf, not be ignored, because a silently ignored safety key fails open (INV-11).
- Go's standard library has no TOML parser. So the parser is Shelf's first direct Go dependency.
- [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified) lets a direct dependency in only through an accepted record and the `depguard` allowlist. `govulncheck` and `gosec` must pass. The architecture caps direct dependencies at 10.
- The config is written by the operator, not by clients. Its parser still runs on every start and decides the access rules, so a parser bug is a security bug.
- INV-15's threat, T5 (tampered release) in the [threat model](../threat-model.md), whose build inputs include this dependency.

## Decision drivers

1. An unknown key surfaces as an error returned from the decode call itself, with the key and its position, not as metadata the caller must inspect after a decode that succeeded.
2. No transitive dependencies, and no `unsafe`.
3. Permissive licence, maintained, and no known vulnerabilities.
4. Decodes straight into Go structs, so the config package stays small.
5. Errors give the key and its position, so the startup log can name the fix without printing values (INV-14).

## Options considered

All facts were gathered on 2026-12-22. The evidence follows below.

| Option | For | Against |
|---|---|---|
| **A. `github.com/pelletier/go-toml/v2` v2.4.3** | MIT. No `require` in its `go.mod`. No `unsafe`. TOML 1.1.0. `Decoder.DisallowUnknownFields()` makes `Decode` return an error, `*toml.StrictMissingError`, that lists each unknown key with its line and column | Larger: about 8,000 lines compiled in. Its `Error()` text is generic; the key names come from the typed error |
| B. `github.com/BurntSushi/toml` v1.6.0 | MIT. No `require`. No `unsafe`. TOML 1.1.0. Smaller: about 4,400 lines compiled in | `Decode` returns no error for an unknown key. After a decode that succeeded, the caller must also check `MetaData.Undecoded()`. Forgetting that check fails open. Last release 2025-12-18 |
| C. A hand-written parser for a TOML subset | No dependency at all | New parser code on a security path, owned and fuzzed by Shelf. The operator's TOML tools and docs would no longer match. More work than either module for no security gain |

## Decision

We will use **`github.com/pelletier/go-toml/v2` at exactly v2.4.3**, decoding with `DisallowUnknownFields()`.

Option A wins on driver 1. Both modules need one opt-in step: go-toml's `DisallowUnknownFields()` is off by default, and `toml.Unmarshal` ignores unknown keys. With go-toml, once that step is taken, an unknown key is an error returned from `Decode` at the call site, with its key and position. With BurntSushi, `Decode` succeeds and the caller must check `MetaData.Undecoded()` separately. Option C adds risk instead of removing it.

### Pin

Story 1.5 adds this to `go.mod` and `go.sum`. The `go.sum` hashes below come from the module proxy and the checksum database.

```text
require github.com/pelletier/go-toml/v2 v2.4.3

github.com/pelletier/go-toml/v2 v2.4.3 h1:GTRvJQutkOSftxIFD5xw9aepkYNuPWmVJpffdDPYVpY=
github.com/pelletier/go-toml/v2 v2.4.3/go.mod h1:2gIqNv+qfxSVS7cM2xJQKtLSTLUE9V8t9Stt+h56mCY=
```

### `depguard` allowlist entry

Story 1.5 adds this one entry to the strict `depguard` allow list in `.golangci.yml`. It names only this module. Shelf's own module path and `$gostd` must also be on that list, but they are not dependencies.

```yaml
          allow:
            - github.com/pelletier/go-toml/v2
```

### How Shelf uses it

- `internal/config` is the only package that imports it.
- `internal/config` decodes through exactly one function, which calls `toml.NewDecoder(r)`, then `DisallowUnknownFields()`, then `Decode(&cfg)`. It never calls `toml.Unmarshal`, which ignores unknown keys. The unknown-key config tests in Confirmation guard that function.
- On a `*toml.StrictMissingError` (found with `errors.As`), Shelf logs each `Errors[i].Key()` and `Errors[i].Position()`, then refuses to start.
- Shelf does not log `StrictMissingError.String()`. That text quotes nearby lines of the file, and later configs may hold secrets (INV-14).

## Evidence

### Unknown keys are an error

The probe module lives in the scratchpad and is not part of the repo. It decodes three samples into a struct with `host`, `files_port`, `read_only` and a `[[folder]]` table with `name` and `path`:

- **known keys:** every key matches the struct.
- **misspelt key:** `read_only` is written `read_onyl`.
- **misspelt nested key:** `path` is written `paht` inside `[[folder]]`.

go-toml v2.4.3 with `DisallowUnknownFields()`, verbatim output (`go run ./gotoml`, exit 0):

```text
misspelt nested key: error: strict mode: fields in the document are missing in the target struct
misspelt nested key: *toml.StrictMissingError, 1 key(s):
3| [[folder]]
4| name = "photos"
5| paht = "/mnt/user/photos"
 | ~~~~ unknown field
misspelt nested key: key [folder paht] at line 5, column 1
known keys: ok {Host:shelf.example.ts.net FilesPort:8443 ReadOnly:true Folders:[{Name:photos Path:/mnt/user/photos}]}
misspelt key: error: strict mode: fields in the document are missing in the target struct
misspelt key: *toml.StrictMissingError, 1 key(s):
1| host = "shelf.example.ts.net"
2| files_port = 8443
3| read_onyl = true
 | ~~~~~~~~~ unknown field
4|
5| [[folder]]
6| name = "photos"
misspelt key: key [read_onyl] at line 3, column 1
```

BurntSushi/toml v1.6.0 on the same samples, verbatim output (`go run ./burnt`). `Decode` returns nil; only `Undecoded()` shows the key:

```text
misspelt nested key: Decode returned nil error
misspelt nested key: MetaData.Undecoded() = [folder.paht] (caller must check)
known keys: Decode returned nil error
known keys: ok {Host:shelf.example.ts.net FilesPort:8443 ReadOnly:true Folders:[{Name:photos Path:/mnt/user/photos}]}
misspelt key: Decode returned nil error
misspelt key: MetaData.Undecoded() = [read_onyl] (caller must check)
```

### Supply chain

| Fact | go-toml v2.4.3 (chosen) | BurntSushi/toml v1.6.0 | Source |
|---|---|---|---|
| Release date | 2026-07-05 02:25:11 UTC; also `@latest` | 2025-12-18 12:15:22 UTC; also `@latest` | `proxy.golang.org/<module>/@v/<version>.info` and `/@latest` |
| Source commit | `071a36c2a57244f2e70369bfc69889fda2a1f60f`, tag `v2.4.3` | `52534926c55b4cd85b05aee90569dd0668b8cf30` | Same `.info` response (`Origin`) |
| Licence | MIT (`LICENSE`) | MIT (`COPYING`) | The module zip |
| Transitive dependencies | None: `go.mod` has no `require` (`go 1.21.0`) | None: `go.mod` has no `require` (`go 1.18`) | The module's `go.mod` |
| Packages compiled in | `go-toml/v2`, `unstable`, `internal/tracker`, `internal/parserbridge` | `toml`, `internal` | `go list -deps` on the probe |
| Lines compiled in (non-test) | 8,008 | 4,385 | `wc -l` over those packages' `GoFiles` |
| `unsafe` | Not imported by any file | Not imported by any file | `grep -rl '"unsafe"'` over the module, tests excluded |
| TOML version | 1.1.0 | 1.1.0 | Each module's `README.md` |
| `govulncheck` | No vulnerabilities found | No vulnerabilities found | See below |

`govulncheck` on the chosen module (`go run golang.org/x/vuln/cmd/govulncheck@latest -show verbose ./gotoml`, exit 0):

```text
Fetching vulnerabilities from the database...

Checking the code against the vulnerabilities...

The package pattern matched the following root package:
  probe/gotoml
Govulncheck scanned the following 2 modules and the go1.27.5 standard library:
  probe
  github.com/pelletier/go-toml/v2@v2.4.3

No vulnerabilities found.
```

Scanner: `govulncheck@v1.11.0`, Go 1.27.5, database `https://vuln.go.dev` updated 2026-12-16 21:59:06 UTC.

## Consequences

- **Easier:** story 1.5 writes the config package against a decoder that already rejects unknown keys at any depth. Startup errors can name the key and line.
- **Harder:** Shelf carries about 8,000 lines of third-party parser. It uses 1 of the 10 direct dependency slots; wazero, go-ffmpreg and gen2brain/heic are planned for E03.
- **Accepted cost:** go-toml is larger than BurntSushi. We accept that for a strict mode that reports unknown keys as an error from `Decode` itself.
- **Risk:** a future version could change strict-mode behaviour. The pin is exact, and the config tests below would catch a change.
- **Upgrade:** any version change gets a short amendment to this record: new proxy date and commit, `go.mod` diff showing still no `require`, `govulncheck` result, and the config tests passing.

## Confirmation

- Story 1.5's config tests include a misspelt top-level key and a misspelt nested key. Both must stop startup, and the log must name the key.
- `depguard` in strict mode fails on any import not on the allowlist (INV-15).
- `govulncheck ./...` and `gosec` run in CI and block on a finding.
- `go.sum` holds the hashes above; the Go toolchain checks them against the checksum database.

## Links

- Implements [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified). Supports INV-11 and INV-14.
- INV-15's threat, T5 (tampered release), in the [threat model](../threat-model.md); this dependency is one of its build inputs.
- Config convention and deferred decisions in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- The [htmx pin record](../decision-record-htmx-pin/decision-record-htmx-pin.md) is the other supply-chain pin for story 1.5.
