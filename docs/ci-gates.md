# CI gates

Every pull request runs `.github/workflows/ci.yml`. Its five gate jobs enforce the security invariants (`docs/security-invariants.md`) that a machine can check. A sixth job, `gates`, passes only when all five succeeded, so it is the one check to require before a merge. A skipped, cancelled or failed job fails it.

| Job | What it runs |
|---|---|
| `test` | `go mod verify`, `go mod tidy -diff`, `go vet ./...`, `go test ./...` |
| `lint` | `golangci-lint config verify` and `golangci-lint run`, both with `-c .golangci.yml` |
| `lint-gates` | `deploy/ci/check-lint-gates.sh` (below) |
| `vuln` | `govulncheck ./...` |
| `release` | `deploy/ci/build-release.sh`, then `deploy/ci/check-release-build.sh` on the binary and `--self-test` ([release-build.md](release-build.md)) |

The workflow pins the Go environment: `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`, `GOPROXY=https://proxy.golang.org`, `GOSUMDB=sum.golang.org`, and `GONOSUMDB`, `GOPRIVATE`, `GONOPROXY` and `GOINSECURE` empty.

## Lint (`.golangci.yml`)

- **depguard**: imports only from the standard library, Shelf and the ADR-approved modules (INV-15). Banned everywhere: `os/exec`, `plugin`, `net/http/cgi`, `go/build`, `go/importer` and `unsafe` (INV-02). go-toml only in `internal/config` itself (E01-REQ-44).
- **forbidigo**: the INV-01 file-system calls (`os`, `path/filepath`, `io/ioutil` and file-opening helpers such as `zip.OpenReader` and `tls.LoadX509KeyPair`), excluded only in files directly in `internal/fsroot`, `internal/config` and `internal/state`. Never excluded: `http.FileServer` and friends, unix sockets, `template.ParseFiles`/`ParseGlob`, `os.StartProcess`, and every `syscall.*Syscall*`, `Exec`, `ForkExec` and `StartProcess`. All other `syscall` use is banned outside those three packages. INV-06: `text/template` and the `html/template` trusted-content conversions.
- **gosec** and **nolintlint**: a `#nosec` must name its rule and give a reason, and a `//nolint` must name its linter and say why.

## `deploy/ci/check-lint-gates.sh`

It runs every check, prints `ok` or `FAIL` for each, and exits non-zero on any `FAIL`.

- **Gate-config pin**: `.golangci.yml` must match the SHA-256 recorded in the script. Every rule, exclusion and setting in it is a gate.
- **Messages**: every forbidigo `msg` and depguard `desc` is distinct, none contains another, and each is the `match=` of a fixture for that linter. A new ban therefore needs a fixture.
- **Dependency pins** (`deploy/ci/pins.txt`): `go.sum` holds exactly the pinned lines. `go.mod` holds exactly the module line, the pinned `go` line and the pinned requires; a `toolchain`, `godebug`, `replace`, `exclude`, `retract`, `tool` or `ignore` directive fails. `go list -m all` lists only Shelf and the pinned modules, and the depguard allow list is exactly `$gostd`, Shelf and the pinned direct modules.
- **Repo tree**, over every file git would commit, minus the allowlisted nested module (the Landlock probe):
  - no other nested `go.mod`, no `go.work`, no `vendor/` directory;
  - no assembly, `.syso`, C, C++, Objective-C, Fortran or SWIG files;
  - no `.go` file under a `_*`, `.*` or `testdata` directory, which `./...` skips but code can still import;
  - no file name suffix for a GOOS or GOARCH other than linux/amd64, and no `//go:build` or `// +build` line (the allowlist is empty), so lint sees every file;
  - no `//go:` directive except `//go:embed`: `//go:linkname`, `//go:cgo_*`, `//go:generate`, `//go:debug` and unknown ones fail;
  - no `//line` directive, which could move an issue into an excluded path;
  - imports read from the source, whatever the build tags: no `os/exec`, `plugin`, `unsafe`, `net/http/cgi`, `go/build`, `go/importer`, `text/template` or `import "C"`, no escaped import path, and no import line outside gofmt form;
  - no `//nolint` or `/* nolint */`, in any case, that is bare or names `all`, `forbidigo` or `depguard`.
- **Fixtures** (`deploy/ci/lint-fixtures/*.go.txt`): each one is dropped into a copy of the module and must fail its gate, naming the target file, the linter or check, and the expected message. The copy holds every top-level directory with Go code. A lint fixture must make golangci-lint exit 1 with no `typecheck` issue, and the clean copy must pass every check. The script header gives the fixture format.

## Changing the gates

`.github/workflows/ci.yml`, `.golangci.yml`, everything under `deploy/ci/` (scripts, fixtures, `pins.txt`), `go.mod`, `go.sum` and `docs/security-invariants.md` are the gates. They come from the pull request under test, so a change to them needs the author's review, not just a green run. An edit to `.golangci.yml` must also update `golangci_sha256` in `check-lint-gates.sh`; that line in a diff is the signal.

### Bumping a dependency

A new version of a module already in `pins.txt` changes only `go.mod`, `go.sum` and `pins.txt`:

1. `go get <module>@<version>`, then `go mod tidy`.
2. Copy the new `require` line(s) from `go.mod` and every line of `go.sum` into `pins.txt`, as `require …` and `sum …` lines, and remove the old ones.
3. Run `deploy/ci/check-lint-gates.sh` and `govulncheck ./...`.

A go-toml upgrade also amends the TOML parser ADR (`_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md`), which pins the version. A new module needs its own ADR (INV-15) and an entry in the depguard allow list, which changes `.golangci.yml` and so its hash.

## Known gaps

These stay open; later stories or reviews should keep them in mind:

- `net.Dial("unix", …)` and `net.Listen("unix", …)` take the network as a string, so lint cannot tell a unix socket from TCP.
- `mime/multipart` and `http.Request.ParseMultipartForm`, `FormValue` and `FormFile` can write temp files outside `fsroot`; uploads (INV-12) must stream with `MultipartReader`.
- Helpers on an `fs.FS` (`fs.ReadFile`, `fs.WalkDir`, `template.ParseFS`) are allowed; the only `fs.FS` values that reach real files come from `os.DirFS` (banned) or `fsroot`.
- The import check reads source text, not the parser's view; it fails closed on any import line outside gofmt form instead of guessing.
