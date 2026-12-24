# Security review: story 1.10 CI gates

Reviewed 2026-12-24: the diff `f19efeb..f011ef5` (PR #10), against `docs/security-invariants.md`. The installed review skill has no security lens, so two lenses ran with a brief to find gate bypasses: **adversarial** (A, 20 findings) and **edge-case hunter** (E, 14 findings). Where both lenses found the same thing, the overlap is noted. E marks a finding as "probed" when the reviewer ran it and saw the gate pass.

## Recommended before story 1.5: close the bypasses

Each fix is a small config or script change, with a fixture.

| # | Bypass | Lens | Fix |
|---|---|---|---|
| 1 | `unsafe` plus `//go:linkname` gives a local name for `syscall.Exec` or `os.Open` that forbidigo never matches | A1 | Ban `unsafe` in depguard; fail on `go:linkname` and `go:cgo_` directives |
| 2 | Assembly `.s`, `.syso` objects and C files compile in but are never linted | A2 | Fail if any `*.s`, `*.S`, `*.syso`, `*.c`, `*.h`, `*.cc` or `*.m` file is tracked |
| 3 | `net/http/cgi`, `go/build` and `go/importer` run processes but are allowed as standard library | A3 | Deny them in `no-exec` |
| 4 | `syscall.AllThreadsSyscall(6)` is missing from the exec ban, so `SYS_EXECVE` works inside fsroot, config and state | A5, E (probed) | Ban `^syscall\.(.*Syscall.*\|Exec\|ForkExec\|StartProcess)$` everywhere |
| 5 | The INV-01 list misses `os.CopyFS`, `Chdir`, `NewFile`, `filepath.Glob`, `EvalSymlinks`, unix-socket `net.Dial`/`Listen`, and others | A4, E (probed) | Widen the patterns. Record what stays open, such as `crypto/tls.LoadX509KeyPair`, multipart temp files and `ParseFiles` |
| 6 | The exclusion path covers subpackages (`internal/config/x/`), and the depguard glob matches `internal/config` at any depth | A6 | Anchor both to the three package directories |
| 7 | Code under `_x/`, `.x/` or `testdata/` can be imported but is never linted | A7 | Fail on any `.go` file under such a directory outside `deploy/ci` |
| 8 | Files behind build tags or a GOOS suffix are never linted, though INV-02 says "anywhere" | A8 | A tag-blind grep for banned imports (`os/exec`, `plugin`, `unsafe`) in every `.go` file, plus an allowlist of `//go:build` lines |
| 9 | A committed `vendor/` switches the build to vendored source, which `go mod verify` does not check. Also `toolchain`/`godebug` lines, `//go:debug`, and GOTOOLCHAIN=auto | A9, E | Fail on `vendor/`. Pin go.mod by exact content. Set `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`, `GOPROXY` and `GOSUMDB` in CI. Fail on `//go:debug` |
| 10 | The release check passes arm64, `-gcflags`, `-X` ldflags and a dirty tree | A14, E (probed) | Require the exact build keys (GOOS, GOARCH, no `-gcflags`/`-asmflags`, `-buildmode=exe`, `vcs.modified=false`). Better: rebuild with the release command and compare SHA-256. Clear GOEXPERIMENT and GOAMD64 in `build-release.sh` |
| 11 | Only the strict allow list is pinned. A PR can change `list-mode`, `files`, or `linters.exclusions` | A10, A12, E | Pin the whole depguard, forbidigo and exclusions blocks by exact text or hash. Run lint with `-c .golangci.yml` |
| 12 | The `nolint` grep is case-sensitive and misses `/* */` comments, and `\|\| true` hides a grep error | A12, E | `grep -riE` over both comment forms; fail if grep's exit code is above 1 |
| 13 | The fixture harness: `match=` is optional, a typecheck failure can pass, the baseline copies only `cmd internal web`, and nothing ensures every rule has a fixture | A13 | Require `match=`; fail on typecheck issues; copy every directory with Go files; require each `msg:`/`desc:` to appear in some fixture |
| 14 | `//go:generate` is not banned | A11 | Fail on any `//go:generate` line |

## Needs your decision: who can change the gates

| # | Finding | Lens | Options |
|---|---|---|---|
| 15 | The workflow, lint config, script and fixtures all come from the PR under test, and green PRs auto-merge with no human. So one PR can turn off a gate and still show green | A10 | (a) The auto-merge rule refuses PRs that touch `.github/**`, `.golangci.yml`, `deploy/ci/**`, `go.mod`, `go.sum` or `docs/security-invariants.md`, and you review those. (b) The pinned hashes from #11 alone: a gate change then has to edit the hash too, which is visible in the diff but still merges automatically. (c) CODEOWNERS plus branch protection, which you set on GitHub |
| 16 | No single required check exists. Branch protection (a GitHub setting) decides which jobs must pass, and the merge agent must see `success` for the head commit, not just no failures | A11, A20 | Add a `gates` job that needs all five, make it the required check, and have auto-merge require it |

## Page check (web/web_test.go): later, or with story 5

| # | Finding | Lens |
|---|---|---|
| 17 | The tag regex stops at the first `>`, even one inside a quoted attribute, so `<p title=">" onclick=…>` hides the handler | A16, E (probed) |
| 18 | Attributes with no space before them are missed: `src="x"onerror=`, `<img/onerror=…>` | E (probed) |
| 19 | A `<link>` whose `rel` can't be read is skipped, not failed | E (probed) |
| 20 | No ban on `<base>`, `javascript:` URLs, `<iframe>`, `<object>`, `<embed>` or `<meta http-equiv>` | A16, E (probed) |
| 21 | Pages render with nil data only (a note is already on story 5) | A16, E |
| 22 | "htmx-config is first in `<head>`" is checked for the base template only, not for pages | E |

Fix: a small quote-aware tag scanner in the test (no new dependency), the extra bans, and a check that htmx-config comes first on every page.

## Larger or lower value

| # | Finding | Lens | Note |
|---|---|---|---|
| 23 | INV-06: raw HTML writes (`fmt.Fprintf(w, "<p>%s", …)`) pass every gate | A15 | Route-level check: every `text/html` response goes through `RenderPage`. Fits story 5 (routes, route audit) |
| 24 | `template.HTML` returned through a FuncMap or a type alias | A17 | Most of it closes with #6 and #8. A FuncMap reflection test when FuncMaps appear |
| 25 | The static handler sends no `Cross-Origin-Resource-Policy` or `Cache-Control` | A18 | Small hardening, not a bypass |
