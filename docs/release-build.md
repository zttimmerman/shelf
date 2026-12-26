# Release build

Every Shelf release binary is built with one command, kept in [`deploy/ci/build-release.sh`](../deploy/ci/build-release.sh) (E01-REQ-47):

```sh
env -u GOEXPERIMENT -u GOFIPS140 -u GODEBUG -u GOAMD64 … \
  GOENV=off GOTOOLCHAIN=local GOFLAGS= GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o bin/shelf ./cmd/shelf
```

Run it as `deploy/ci/build-release.sh [output path]`. `GOOS` and `GOARCH` default to `linux` and `amd64`; nothing else comes from the caller's environment.

| Setting | Why |
|---|---|
| `CGO_ENABLED=0` | A static binary with no C toolchain or libc in the build or the image. Landlock is applied to every thread with `syscall.AllThreadsSyscall`, which needs `CGO_ENABLED=0` (Landlock ADR). Files with `//go:build cgo` or `!cgo` are picked the same way in tests and in the release, because CI runs `go test` with `CGO_ENABLED=0` too. |
| `GOWORK=off` | A `go.work` file cannot add modules, such as the development identity stand-in, to the release build (stand-in ADR, X-0 and X-2). Only `go.mod` and `go.sum` decide what is built. |
| `GOOS=linux GOARCH=amd64` | The release target, Unraid 7 on x86-64. CI runs `go test ./...` with the same values. |
| `GOFLAGS=` (empty) | Flags from the environment, such as `-tags` or `-mod=mod`, cannot leak into the release build. |
| `GOENV=off` | Settings saved with `go env -w`, such as `GOAMD64=v3` or `GOFLAGS`, are ignored. |
| `GOTOOLCHAIN=local` | The installed Go builds the binary; go.mod cannot switch to another toolchain. |
| Unset `GOEXPERIMENT`, `GOFIPS140`, `GODEBUG` and the per-architecture variables (`GOAMD64`, `GOARM64`, …) | Each takes its default, so `GOAMD64=v1`, no experiments and no FIPS mode. |
| `-trimpath` | No build-machine paths in the binary, which also makes the build reproducible across machines. |
| `-ldflags="-s -w"` | Strips the symbol table (`-s`) and DWARF debug data (`-w`). The binary is smaller, for the 150 MB image limit. The build info that the release checks read survives stripping. |
| No `-tags` | Every build tag changes which files are compiled. The release build uses none, so it is built from exactly the files lint and tests see. |

## Checking a binary

`deploy/ci/check-release-build.sh <binary>` prints `ok` or `FAIL` for each check and exits non-zero on any `FAIL`:

- The build settings in `go version -m` are exactly `-buildmode=exe`, `-compiler=gc`, `-trimpath=true`, `CGO_ENABLED=0`, `GOOS=linux`, `GOARCH=amd64` and `GOAMD64=v1`, plus the `vcs` keys. Any other setting fails, by name: `-tags`, `-gcflags`, `-asmflags`, `-ldflags`, `GOEXPERIMENT`, `GOFIPS140`, `-race`, `DefaultGODEBUG` and the rest.
- When the build has vcs info, `vcs.modified=false`: the binary was built from a clean, committed tree. A build with no vcs info (outside a checkout) skips this with an `ok` line that says so. CI's checkout has vcs info, and `bin/` is ignored by git, so the release build there is checked.
- `-s` and `-w`, read from the binary: no symbol table (`go tool nm`) and no DWARF section (`readelf -S`). Go leaves `-ldflags` out of the `go version -m` build info whenever `-trimpath` is set ([go.dev/issue/52372](https://go.dev/issue/52372)), so the flag itself is never visible in a release binary; its effect is.
- Reproducibility: the script runs `build-release.sh` again from the same checkout into a temp path, and the two SHA-256 sums must match. This catches what build info cannot show, such as `-X` or other extra `-ldflags`, and a different Go toolchain.

`deploy/ci/check-release-build.sh --self-test` builds the release binary and eight wrong ones (no `-trimpath`, no `-s -w`, `-tags`, `CGO_ENABLED=1`, `GOARCH=arm64`, `GOAMD64=v3`, `-gcflags`, and `-ldflags="-s -w -X main.x=y"`), and fails unless the check passes the first and fails each wrong one, naming the setting. CI runs both on every pull request. Run them on a committed tree: in a dirty one the `vcs.modified` check fails, as it should.

`deploy/ci/check-release-build.sh --settings <binary>` leaves out the reproducibility check. `check-release-exclusion.sh` uses it, also on the binary copied out of the production image: that one is built with no `.git`, so it has no vcs info and its bytes differ from a rebuild in a checkout.

The checks are shell, not Go tests: building or running a binary from Go needs `os/exec`, which INV-02 bans. [`check-release-exclusion.sh`](ci-gates.md#deploycicheck-release-exclusionsh) checks that the same binary holds nothing of the development identity stand-in. [`docs/ci-gates.md`](ci-gates.md) lists every CI gate.
