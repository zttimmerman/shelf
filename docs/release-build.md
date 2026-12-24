# Release build

Every Shelf release binary is built with one command, kept in [`deploy/ci/build-release.sh`](../deploy/ci/build-release.sh) (E01-REQ-47):

```sh
CGO_ENABLED=0 GOWORK=off GOOS=linux GOARCH=amd64 GOFLAGS= \
  go build -trimpath -ldflags="-s -w" -o bin/shelf ./cmd/shelf
```

Run it as `deploy/ci/build-release.sh [output path]`. `GOOS` and `GOARCH` default to `linux` and `amd64`.

| Setting | Why |
|---|---|
| `CGO_ENABLED=0` | A static binary with no C toolchain or libc in the build or the image. Landlock is applied to every thread with `syscall.AllThreadsSyscall`, which needs `CGO_ENABLED=0` (Landlock ADR). Files with `//go:build cgo` or `!cgo` are picked the same way in tests and in the release, because CI runs `go test` with `CGO_ENABLED=0` too. |
| `GOWORK=off` | A `go.work` file cannot add modules, such as the development identity stand-in, to the release build (stand-in ADR, X-0 and X-2). Only `go.mod` and `go.sum` decide what is built. |
| `GOOS=linux GOARCH=amd64` | The release target, Unraid 7 on x86-64. CI runs `go test ./...` with the same values. |
| `GOFLAGS=` (empty) | Flags from the environment, such as `-tags` or `-mod=mod`, cannot leak into the release build. |
| `-trimpath` | No build-machine paths in the binary, which also makes the build reproducible across machines. |
| `-ldflags="-s -w"` | Strips the symbol table (`-s`) and DWARF debug data (`-w`). The binary is smaller, for the 60 MB image limit. The build info that the release checks read survives stripping. |
| No `-tags` | Every build tag changes which files are compiled. The release build uses none, so it is built from exactly the files lint and tests see. |

## Checking a binary

`deploy/ci/check-release-build.sh <binary>` prints `ok` or `FAIL` for each setting and exits non-zero on any `FAIL`:

- `CGO_ENABLED=0`, `-trimpath=true` and no `-tags`, read from `go version -m`.
- `-s` and `-w`, read from the binary: no symbol table (`go tool nm`) and no DWARF section (`readelf -S`). Go leaves `-ldflags` out of the `go version -m` build info whenever `-trimpath` is set ([go.dev/issue/52372](https://go.dev/issue/52372)), so the flag itself is never visible in a release binary; its effect is.

`deploy/ci/check-release-build.sh --self-test` builds the release binary and four wrong ones (no `-trimpath`, no `-s -w`, `-tags`, `CGO_ENABLED=1`), and fails unless the check passes the first and fails each wrong one, naming the setting. CI runs both on every pull request.

The checks are shell, not Go tests: building or running a binary from Go needs `os/exec`, which INV-02 bans. Story 11's `check-release-exclusion.sh` adds the stand-in exclusion checks on the same binary.
