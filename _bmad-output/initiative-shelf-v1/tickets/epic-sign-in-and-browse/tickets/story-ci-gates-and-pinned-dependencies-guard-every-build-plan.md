---
title: 'CI gates and pinned dependencies guard every build'
type: feature
ticket: '10'
created: '2026-12-23'
status: in-review
baseline_revision: 'f19efeb9dcd9155e5cba8139804976074833e456'
route: full
route_source: auto
risk: high
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 1
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-44, E01-REQ-45, E01-REQ-47; INV-01, INV-02, INV-06, INV-15; threats T5, E1, I3

**Problem:** The repo has no Go code and no CI, so nothing yet enforces the filesystem, exec, template and dependency invariants, and the two pinned supply-chain inputs are not in the tree.

**Approach:** Add the Go module, a `web` package that embeds the pinned htmx and stylesheet, serves them with its own handler and renders pages from one base template, a strict `.golangci.yml`, a fixture script that proves each gate fails, the release build command (script and doc), and a GitHub Actions workflow that runs all of it on every pull request.

## Boundaries & Constraints

**Always:** INV-01 (fs lint ban, no `http.FileServer`), INV-02 (no exec), INV-06 (`html/template` only, `/static`-only scripts and styles), INV-15 (exact pins, strict allowlist, `govulncheck` and `gosec` block). Every suppression carries a written reason. Every gate is proven by a fixture that makes it fail.

**Decisions (author, 2026-12-24, review pass 1):**
- `syscall` is banned: every `syscall` identifier fails `forbidigo` outside `internal/fsroot`, `internal/config` and `internal/state`; raw `syscall.Syscall*`/`RawSyscall*` and the exec calls fail everywhere; `http.NewFileTransport` and `http.NewFileTransportFS` join the INV-01 http ban. A later package that needs `syscall` (story 8, Landlock) is added to the exclusion in a reviewed config change.
- Release flags are proven from the binary: `CGO_ENABLED=0`, `-trimpath=true` and no `-tags` from `go version -m`; `-s` by no symbol table and `-w` by no DWARF section, because Go omits `-ldflags` from build info under `-trimpath`.

**Never:** config loading, decode function, listeners or routes (story 5); the stand-in exclusion script `check-release-exclusion.sh` and its X-checks (story 11); the Dockerfile (story 7); a new Go dependency beyond go-toml; third-party GitHub Actions beyond `actions/checkout` and `actions/setup-go`, each pinned by commit SHA.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| INV-01 | Banned fs API outside the allowed packages | Fixture calling `os.Open` in `internal/web`; one using `http.FileServer` inside `internal/fsroot` | `forbidigo` fails on each | Script reports FAIL if lint passes |
| INV-01 | Allowed package | Same `os.Open` call in `internal/config` | Lint passes | — |
| INV-02 | Exec | Fixtures importing `os/exec`, `plugin`; calling `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec` | `depguard` (imports) or `forbidigo` (calls) fails on each | as above |
| INV-01, INV-02 | Raw syscalls | Fixture calling `syscall.Open` in `internal/web`; fixture calling `syscall.Syscall` inside `internal/fsroot`; fixture calling `http.NewFileTransport` | `forbidigo` fails on each | as above |
| INV-06 | Unsafe templating | Fixture using `text/template`; fixture calling `template.HTML(` | `forbidigo` fails on each | as above |
| INV-15 | Unlisted module | Fixture importing a module not on the allowlist | `depguard` fails | as above |
| E01-REQ-44 | go-toml misuse | Fixture importing go-toml outside `internal/config`; fixture calling `toml.Unmarshal` (in `internal/config`) | `depguard` / `forbidigo` fails | as above |
| E01-REQ-44 | Pin | `go.mod`, `go.sum` | go-toml v2.4.3 with the ADR's two `h1:` hashes; the only third-party allowlist entry | CI check fails on mismatch |
| E01-REQ-45 (T5) | htmx tampered | One byte of `web/static/htmx.min.js` changed | `TestVendoredHTMXMatchesPin` fails naming both hashes | — |
| E01-REQ-45 (I3) | Bad page | Page HTML with a cross-origin script, a stylesheet outside `/static/`, an inline `<script>` or `<style>`, a missing or altered `htmx-config` tag | Page check reports each; the template test fails | — |
| E01-REQ-45 | Static GET | `GET /static/htmx.min.js`, `GET /static/shelf.css` | 200; `text/javascript; charset=utf-8` / `text/css; charset=utf-8`; `nosniff`; CSS holds both indicator rules | — |
| E01-REQ-45 | Static miss | `GET /static/nope.js`, `/static/`, `/static/../x`, `POST /static/htmx.min.js` | 404 for unknown names; 405 for non-GET/HEAD | — |
| E01-REQ-47 | Release build | `go version -m` on the release binary | `CGO_ENABLED=0`, `-trimpath=true`, no `-tags`; no symbol table (`-s`) and no DWARF section (`-w`) in the binary | Check script exits non-zero naming the missing setting |

</frozen-after-approval>

## Code Map

- Repo has no Go code, no `.github/`. Module path: `github.com/zttimmerman/shelf` (origin remote). Go 1.27.5 (spine Stack).
- `.gitattributes` -- add `web/static/htmx.min.js -text` so the pinned bytes survive checkout.
- htmx ADR -- hash `d6fdc75f…f717`, the meta tag string, the two CSS rules and the test body to copy verbatim.
- TOML ADR -- `go.sum` lines and allowlist entry to copy verbatim.
- Stand-in ADR, Negative tests -- story 11's X-2 later checks the same build-info fields; keep this story's check small and separate.
- Tool versions (proxy, 2026-12-23): golangci-lint v2.16.0, govulncheck v1.11.0. Action SHAs: `actions/checkout` v7.0.1 `3d3c42e5aac5ba805825da76410c181273ba90b1`, `actions/setup-go` v7.1.0 `d8cbb8045d7f43706b9177cceb36c1f91a6644d5`.

## Tasks & Acceptance

**Execution:**
- [x] `go.mod`, `go.sum`, `internal/config/doc.go` -- module, `go 1.27.5`, `require github.com/pelletier/go-toml/v2 v2.4.3`; `doc.go` holds only a blank import with a comment that story 5 adds the decoder -- keeps `go mod tidy` from dropping the pin without adding config loading.
- [x] `cmd/shelf/main.go` -- placeholder `main` that prints "not runnable yet" to stderr and exits 1 -- the release build needs a main package.
- [x] `web/static/htmx.min.js` -- download from the npm tarball (check integrity) and GitHub release, `cmp`, `sha256sum` equals the ADR.
- [x] `web/static/shelf.css` -- the two indicator rules, verbatim.
- [x] `web/templates/base.html` -- `<head>`: the ADR meta tag first, `<link rel="stylesheet" href="/static/shelf.css">`, `<script src="/static/htmx.min.js"></script>`; body `{{block "content" .}}{{end}}`.
- [x] `web/web.go` -- `//go:embed static templates`; `StaticHandler() http.Handler` serving a map built at init from the embedded `static/` names (exact-name lookup, fixed extension→type map, `nosniff`, GET/HEAD only); `RenderPage(w, name, data)` over pages = base + each `templates/pages/*.html` (found with `fs.Glob`, empty for now); `Pages()` lists names.
- [x] `web/htmx_pin_test.go` -- the ADR test, verbatim.
- [x] `web/web_test.go` -- page check (`checkPage(html) []string`) applied to base and every page; fixture table of bad pages, each must yield a problem; static handler table from the matrix.
- [x] `.golangci.yml` -- see Design Notes.
- [x] `deploy/ci/lint-fixtures/*.go.txt`, `deploy/ci/check-lint-gates.sh` -- each fixture's first line names its target path and expected linter; the script copies the repo to a temp dir, drops in one fixture at a time, runs `golangci-lint run`, and requires a non-zero exit whose output names that linter; one allowed-case fixture must pass. It also fails on any `nolint` naming `forbidigo`/`depguard` or a bare `//nolint`, and checks the `go.sum` pin lines. Runs every case, then exits non-zero on any FAIL.
- [x] `deploy/ci/build-release.sh`, `deploy/ci/check-release-build.sh`, `docs/release-build.md` -- the one release command; the `go version -m` check; the doc quotes the command and why each flag is there.
- [x] `.github/workflows/ci.yml` -- `pull_request` and push to `main`; `permissions: contents: read`; env `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOWORK=off`; jobs: test (`go vet`, `go test ./...`, `go mod verify`, `go mod tidy -diff`), lint (`golangci-lint run`), lint-gates (script), vuln (`govulncheck ./...`), release (build + check). Tools by `go install …@<exact version>`.

**Acceptance Criteria:**
- WHEN the clean tree is pushed, every CI job shall pass.
- WHEN a pull request adds an `os/exec` fixture, changes a byte of htmx, or imports go-toml outside `internal/config`, CI shall fail on each (manual Verify line, checked on the PR).

## Implementation Notes

- htmx: npm tarball SHA-512 matched npm `integrity`; `package/dist/htmx.min.js` and the GitHub release asset are `cmp`-identical; SHA-256 `d6fdc75f…f717`, 52,182 bytes.
- `go.sum` from `go mod tidy` is exactly the ADR's two lines.
- `web/web.go` uses two embed directives, `//go:embed static` into `staticFS` (the name the ADR test reads) and `//go:embed templates` into `templateFS`, rather than one `//go:embed static templates`, so the pin test hashes a FS that holds only served files.
- `.golangci.yml` adds, beyond Design Notes: `issues.uniq-by-line: false` (without it gosec's G203 on `template.HTML(` hid forbidigo's issue on the same line, so the fixture failed for the wrong linter), `max-issues-per-linter: 0` / `max-same-issues: 0`, `exclusions.generated: disable` (a "Code generated" header cannot hide a banned call; fixture proves it), and gosec `nosec-require-rules` + `nosec-require-justification` (a bare `#nosec` suppresses nothing; fixture proves it).
- Page check also rejects inline `style=` and `on*=` attributes, protocol-relative and `..` script paths, and a second or moved `htmx-config` tag.
- `check-lint-gates.sh` also checks that `go.sum` holds only the two pin lines, `go list -m all` lists only shelf and go-toml, and the strict depguard allow list is exactly `$gostd`, shelf, go-toml. It refuses `//nolint:all` as well as bare and forbidigo/depguard ones; two `nolint-check` fixtures prove that check fails.
- `build-release.sh` also sets `GOFLAGS=` empty, so `-tags` or `-mod=mod` from the environment cannot reach the release build.

## Plan Change Log

- 2026-12-23, `-ldflags` not in `go version -m`: Go omits `-ldflags` from build info whenever `-trimpath` is set (go.dev/issue/52372; `cmd/go/internal/load/pkg.go`). The release binary therefore never shows `-ldflags="-s -w"` there, so the matrix row's literal check is impossible. `check-release-build.sh` reads `CGO_ENABLED`, `-trimpath` and `-tags` from `go version -m`, and checks `-s` by `go tool nm` reporting "no symbol section" and `-w` by no `.debug_*`/`.zdebug_*` ELF section (`readelf -S`). Story 11's X-2 (stand-in ADR) assumes the same field and needs the same change. `--self-test` builds four wrong binaries (no `-trimpath`, no `-s -w`, `-tags`, `CGO_ENABLED=1`) to prove the check fails on each; CI runs it.
- 2026-12-24, review pass 1 intent gaps (#3 syscall route, #7 frozen `-ldflags` row): the author decided both; the decisions are in the frozen block. Both are additive to the built code, so it was patched in place rather than reverted. KEEP: everything else in the build, including the binary-based `-s -w` check and its `--self-test`.

## Review Triage Log

Pass 1 (quick lens), 2026-12-23. Verdicts: high 0, medium 4, low 3, false 0, maybe-false 0.

| # | Finding | Verdict | Route | Evidence / action |
|---|---|---|---|---|
| 1 | `gosec-nosec-no-reason` fixture passes even if a bare `#nosec` were honoured: the unsuppressed `crypto/md5` import trips G501 | medium | patch | Reproduced: with G501 suppressed (with a reason) the bare `#nosec G401` still reports G401, and adding `-- reason` clears it. So the setting works but the fixture does not prove it. Suppress G501 in the fixture and require G401 |
| 2 | INV-01 http fixture calls `http.FileServerFS`, not `http.FileServer` named by INV-01 and the matrix | low | patch | Fixture line 8. Direct fix: call `http.FileServer` |
| 3 | Bans leave `syscall.Open`/`Unlink`/..., raw `syscall.Syscall` with `SYS_EXECVE`, and `http.NewFileTransport(FS)` open | medium | intent_gap | `syscall` is in `$gostd`; no forbidigo pattern covers these. Closing it decides which packages may use `syscall` (story 5's owner check, story 8's Landlock), which the frozen intent does not settle |
| 4 | `check-lint-gates.sh` matches the linter tag and target path anywhere in the output, not on one issue line, and never checks the rule or message | medium | patch | Line 175. That is what let #1 pass for the wrong reason. Match one issue line holding the target, the `(linter)` tag and an optional `match=` text from the fixture header |
| 5a | Page check renders each page with nil data only | low | reject + note | No pages exist yet; a fix now is speculative. Ticket note for story 5 to render pages with representative data |
| 5b | Page check misses `hx-on:*` attributes, which the htmx ADR bans | low | patch | `onAttrRe` is `\son[a-z]+\s*=`. Direct fix: extend the regex and add a fixture |
| 6 | `concurrency` with `cancel-in-progress: true` also cancels `main` push runs | medium | patch | Two quick merges leave the first merge commit with no gate result. Cancel only on `pull_request` |
| 7 | The frozen matrix row "`go version -m` shows `-ldflags="-s -w"`" was changed by a Change Log entry, not by the human; stand-in ADR X-2 has the same flaw | medium | intent_gap | Go omits `-ldflags` under `-trimpath` (verified on `bin/shelf`). The frozen row needs the author's renegotiation; story 11 needs a note |

## Design Notes

- `gosec` runs as golangci-lint's `gosec` linter (same rules, one pinned tool). `nolintlint` with `require-explanation` and `require-specific` gives each suppression a written reason; `#nosec` needs a reason too (`gosec` setting). Enabled linters: default set plus `depguard`, `forbidigo`, `gosec`, `nolintlint`; `run.tests: true`.
- `depguard` rules: `main` strict over `$all`, allow `$gostd`, `github.com/zttimmerman/shelf`, `github.com/pelletier/go-toml/v2`; `no-exec` lax, deny `os/exec`, `plugin`; `toml-config-only` lax over `$all` minus `**/internal/config/**`, deny go-toml. Separate rules avoid relying on allow/deny precedence inside one strict rule.
- `forbidigo` with `analyze-types: true`, patterns with `pkg:` so aliases do not dodge them. Messages carry a prefix so exclusions can be narrow:
  ```yaml
  - pattern: '^os\.(Open|OpenFile|Create|ReadFile|WriteFile|Remove|RemoveAll|Rename|Mkdir|MkdirAll|MkdirTemp|CreateTemp|Stat|Lstat|ReadDir|Chmod|Chown|Lchown|Chtimes|Symlink|Link|Readlink|Truncate|DirFS|OpenRoot|OpenInRoot)$'
    msg: "INV-01 fs: use internal/fsroot"
  ```
  Also `filepath.Walk*` and `ioutil.*` (INV-01 fs); `http.(Dir|FileServer|FileServerFS|ServeFile|ServeFileFS|FS)` (INV-01 http, never excluded); `os.StartProcess`, `syscall.(Exec|ForkExec|StartProcess)` (INV-02); any `text/template` identifier, `html/template.(HTML|JS|JSStr|CSS|HTMLAttr|URL|Srcset)` (INV-06); `toml.Unmarshal` (E01-REQ-44). Exclusion: path `internal/(fsroot|config|state)/`, linter `forbidigo`, text `INV-01 fs:` only.
- Page check uses `regexp` (no HTML parser in std, no new dependency): every `<script` needs `src` starting `/static/`; every `<link rel="stylesheet">` href starts `/static/`; no `<style`; the exact ADR meta tag appears once inside `<head>`. Good enough for Shelf's own templates.
- The fixture script is shell, not a Go test: running golangci-lint from Go needs `os/exec`, which INV-02 bans (same reason as the stand-in ADR's script).

## Verification

**Commands:**
- `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test ./...` -- passes; with one htmx byte flipped, fails naming both hashes.
- `golangci-lint run` -- 0 issues.
- `deploy/ci/check-lint-gates.sh` -- every fixture case `ok`, exit 0.
- `govulncheck ./...` -- no vulnerabilities.
- `deploy/ci/build-release.sh && deploy/ci/check-release-build.sh bin/shelf` -- exit 0; `go version -m` shows the four settings.
- `go mod verify && go mod tidy -diff` -- clean.

**Manual checks (if no CLI):**
- Open the PR; then push throwaway commits adding an `os/exec` fixture, a changed htmx byte and a go-toml import outside `internal/config`, see CI fail on each, and drop them.
- Before story 5 starts: `bmad-review` with the security lens on `.golangci.yml`, the scripts and the workflow (ticket note).
