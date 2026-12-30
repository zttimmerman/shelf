# CI gates

Every pull request runs `.github/workflows/ci.yml`. Its seven gate jobs enforce the security invariants (`docs/security-invariants.md`) that a machine can check. An eighth job, `gates`, passes only when all seven succeeded, so it is the one check to require before a merge. A skipped, cancelled or failed job fails it.

After a merge to `main`, once `gates` has passed, the `publish` job builds the image from the same commit, runs `check-image.sh` on it in full, and pushes that image to `ghcr.io/zttimmerman/shelf` as `sha-<commit>`. It also pushes it as `edge`, but only if the commit is still the tip of `main`, so running an old workflow again does not move `edge` back. A run uses the scripts of its own commit, so this does not hold for runs from before 2026-12-29: do not run those again. If the newest commit fails a gate, `edge` stays where it was until a later one passes. Each commit on `main` has a run of its own, which a later merge does not cancel. `publish` is not a gate, and it never runs for a pull request. It is the only job that may write packages, and only its push step gets the token, besides `actions/checkout`, which needs it. These images are pre-releases: signatures and an SBOM come with the first release (INV-15, E05).

A second workflow, `.github/workflows/scan.yml`, looks every day for known flaws in what the image holds ([below](#the-daily-scan)). It is not a gate.

| Job | What it runs |
|---|---|
| `test` | `go mod verify`, `go mod tidy -diff`, `go vet ./...`, `go test ./...`, the same tests again with the race detector (`-race`, which needs cgo), 30 seconds of `FuzzList` (`internal/fsroot`): random paths and links, none of which may lead out of the folder, 30 seconds of `FuzzVerify` (`internal/viewlink`): random viewing links, of which only the ones Shelf made may pass, 30 seconds of `FuzzRange` (`internal/content`): random `Range` headers, none of which may lead outside the file, 30 seconds each of `FuzzHeader` and `FuzzEstimate` (`internal/media`): random bytes as an image, which may not break the header parser, nor make a decode allocate more than was estimated for it, and `deploy/ci/check-browser.sh` (below) |
| `lint` | `golangci-lint config verify` and `golangci-lint run`, both with `-c .golangci.yml` |
| `lint-gates` | `deploy/ci/check-lint-gates.sh` (below) |
| `vuln` | `govulncheck ./...` |
| `release` | `deploy/ci/build-release.sh`, then `deploy/ci/check-release-build.sh` on the binary and `--self-test` ([release-build.md](release-build.md)). Then `deploy/ci/check-release-exclusion.sh` on the same binary and `--self-test`, `deploy/ci/check-audit-lock.sh` and `deploy/ci/check-landlock.sh --require` on it (below) |
| `dev-stack` | `deploy/ci/check-dev-stack.sh`: the [development stack](dev-stack.md) in Docker (below) |
| `image` | `deploy/ci/check-init.sh`, `deploy/ci/check-publish.sh`, then `deploy/ci/check-image.sh`: the production image in Docker (below) |

`test`, `lint` and `vuln` also run in the development identity stand-in's own module, `deploy/dev/standin`: `go mod tidy -diff`, `go vet`, `go test` with and without `-race`, `golangci-lint` with the same `.golangci.yml`, and `govulncheck`.

The workflow pins the Go environment: `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`, `GOPROXY=https://proxy.golang.org`, `GOSUMDB=sum.golang.org`, and `GONOSUMDB`, `GOPRIVATE`, `GONOPROXY` and `GOINSECURE` empty.

## Lint (`.golangci.yml`)

- **depguard**: imports only from the standard library, Shelf and the ADR-approved modules (INV-15). Banned everywhere: `os/exec`, `plugin`, `net/http/cgi`, `go/build`, `go/importer` and `unsafe` (INV-02), except `unsafe` in the Landlock syscall file (below). go-toml only in `internal/config` itself (E01-REQ-44).
- **forbidigo**: the INV-01 file-system calls (`os`, `path/filepath`, `io/ioutil` and file-opening helpers such as `zip.OpenReader` and `tls.LoadX509KeyPair`), excluded only in files directly in `internal/fsroot`, `internal/config` and `internal/state`. Never excluded: `http.FileServer` and friends, unix sockets, `template.ParseFiles`/`ParseGlob`, `os.StartProcess`, and `syscall.Exec`, `ForkExec` and `StartProcess`. Every `syscall.*Syscall*` is banned everywhere but in the Landlock syscall file. All other `syscall` use is banned outside those three packages. INV-06: `text/template` and the `html/template` trusted-content conversions.
- **gosec** and **nolintlint**: a `#nosec` must name its rule and give a reason, and a `//nolint` must name its linter and say why.

**The Landlock syscall file.** `internal/fsroot/landlock_syscall.go` is the one file that may import `unsafe` and make raw syscalls, because package `syscall` has no Landlock calls (Landlock ADR). Lint excludes it by path from those two bans only. A raw syscall can start a program, so `check-lint-gates.sh` pins the file's contents by SHA-256.

## `deploy/ci/check-lint-gates.sh`

It runs every check, prints `ok` or `FAIL` for each, and exits non-zero on any `FAIL`.

- **Gate-config pin**: `.golangci.yml` must match the SHA-256 recorded in the script. Every rule, exclusion and setting in it is a gate.
- **Messages**: every forbidigo `msg` and depguard `desc` is distinct, none contains another, and each is the `match=` of a fixture for that linter. A new ban therefore needs a fixture.
- **Dependency pins** (`deploy/ci/pins.txt`): `go.sum` holds exactly the pinned lines. `go.mod` holds exactly the module line, the pinned `go` line and the pinned requires; a `toolchain`, `godebug`, `replace`, `exclude`, `retract`, `tool` or `ignore` directive fails. `go list -m all` lists only Shelf and the pinned modules, and the depguard allow list is exactly `$gostd`, Shelf and the pinned direct modules.
- **Dockerfiles** (`deploy/Dockerfile`, the stand-in's, and any other but the Landlock probe's):
  - every `golang` base image has the `go` version in `pins.txt` as its tag, and all of them have the same digest; every base image is pinned by digest;
  - a download has exactly the form `curl -fsSL -o FILE ADDRESS && echo "SHA256  FILE" | sha256sum -c -`, and a `download` line in `pins.txt` with the same address and checksum; a `download` line that no Dockerfile uses fails;
  - only the instructions and `RUN` commands listed in `instruction_check` are allowed, so `ADD`, `wget`, `apk add`, `go install` and `COPY --from` another image fail, and so does anything new until it is added there. `go build` and `tar` may have only the options in use, because others can run a program.
- **Workflows** (`.github/workflows/`): `GO_VERSION` is the `go` version in `pins.txt`, and every `setup-go` step uses it.
  - Every `uses:` is `OWNER/REPO@<commit SHA>`, and every other `*_VERSION` is an exact `vX.Y.Z`. These and the `GO*` settings have the same value wherever they are set. A setting that a workflow leaves out is not noticed.
  - A tool is installed only by `run: go install "PACKAGE@${NAME_VERSION}"`. `go get`, `go run` with an `@`, and `container:` and `services:` images fail.
- **Repo tree**, over every file git would commit, minus the allowlisted nested modules (the Landlock probe and the identity stand-in):
  - `internal/fsroot/landlock_syscall.go` matches the SHA-256 recorded in the script;
  - no other nested `go.mod`, no `go.work`, no `vendor/` directory;
  - no assembly, `.syso`, C, C++, Objective-C, Fortran or SWIG files;
  - no `.go` file under a `_*`, `.*` or `testdata` directory, which `./...` skips but code can still import;
  - no file name suffix for a GOOS or GOARCH other than linux/amd64, and no `//go:build` or `// +build` line (the allowlist is empty), so lint sees every file;
  - no `//go:` directive except `//go:embed`: `//go:linkname`, `//go:cgo_*`, `//go:generate`, `//go:debug` and unknown ones fail;
  - no `//line` directive, which could move an issue into an excluded path;
  - imports read from the source, whatever the build tags: no `os/exec`, `plugin`, `unsafe` (but in the Landlock syscall file), `net/http/cgi`, `go/build`, `go/importer`, `text/template` or `import "C"`, no escaped import path, and no import line outside gofmt form;
  - no `//nolint` or `/* nolint */`, in any case, that is bare or names `all`, `forbidigo` or `depguard`.
- **Stand-in module** (`deploy/dev/standin`): its `go.mod` holds exactly the module line and the pinned `go` line, and it has no `go.sum`, so it can import only the standard library. Its files pass the same repo-tree checks.
- **Fixtures** (`deploy/ci/lint-fixtures/*.go.txt`): each one is dropped into a copy of the module and must fail its gate, naming the target file, the linter or check, and the expected message. The copy holds every top-level directory with Go code. A lint fixture must make golangci-lint exit 1 with no `typecheck` issue, and the clean copy must pass every check. The script header gives the fixture format.

## `deploy/ci/check-release-exclusion.sh`

It proves that a release binary cannot link, hold or enable the development identity stand-in, which can claim any identity (threat S5). The checks are those of the stand-in ADR (`_bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md`):

| Check | Fails when |
|---|---|
| X-0 | a `go.work` file is anywhere in the checkout, tracked or not |
| X-1 | the release build graph of `cmd/shelf` holds a stand-in package |
| X-2 | the build info names the stand-in module, or `check-release-build.sh --settings` fails |
| X-4 | the binary holds the stand-in's marker, module path or `STANDIN_` |
| X-5 | the binary's flags are not exactly the list in the script (`-config`) |
| X-6 | the binary accepts a stand-in config key, does not name it, or tries to open a port |
| X-8 | a file in the production image has a path with `standin` or `deploy/dev`, or holds one of the X-4 strings |
| X-9 | the production image's config (entrypoint, command, environment, ports, labels and the rest) names the stand-in |

`--image <image>` runs X-8 and X-9; the binary form runs the others. Both need the thing they check: the `image` job gives them the production image and the binary copied out of it.

It runs every check, prints `FAIL` for a check that cannot run, and exits non-zero on any `FAIL`. `--self-test` (X-10) makes four wrong builds in copies of the checkout: the stand-in as a dependency, through a `go.work`, a build tag, and no release flags. It fails unless the script passes a clean build and fails each wrong one, naming what is wrong. It also tries a missing binary and a program that accepts every stand-in key. `--image-self-test <image>` does the same for X-8 and X-9, with six wrong images made from the given one and a missing image. X-7 is `TestConfigRefusesStandInKeys` in `internal/config`.

A new Shelf flag must be added to `want_flags` in the script.

## `deploy/ci/check-audit-lock.sh`

It checks the lock on the audit folder ([audit.md](audit.md)) between processes, which a Go test cannot start (INV-02):

- Two release-built Shelf processes share a state directory. The second must start, log exactly one `ERROR` line, for the step `lock`, and leave the audit folder unchanged. After both stop, a third must start with no error.
- `flock(1)` holds the lock while `TestLockHeldByAnotherProcess` in `internal/state` writes entries. They must reach stdout only. After the test tells it to let go, the next entry must reach the file. Elsewhere `go test` skips this test, so the script fails unless it ran.

## `deploy/ci/check-landlock.sh`

It checks [Landlock](config.md#landlock) on the kernel it runs on. Landlock binds a process for good, so no ordinary `go test` may apply it:

- The release binary must start, log one line about Landlock, list a folder, with a link to its file, and write its audit file. The line is `landlock enforced`, or one `landlock unavailable` warning on a kernel without it.
- Where it is enforced, `TestLandlockEnforced` in `internal/fsroot` runs alone. It restricts itself with the real rules, then makes system calls directly, past `os.Root`. The kernel must refuse each one outside the rules, on threads from before the restriction too. Elsewhere `go test` skips this test, so the script fails unless it ran.

`--require` fails on a kernel without Landlock. CI uses it, because the author's server has none: only CI runs the enforced case.

## `deploy/ci/check-browser.sh`

It starts chromedriver and runs `TestBrowser` in `cmd/shelf`, which drives Chrome over WebDriver with the standard library only. Both programs are the ones on GitHub's runner, so nothing is installed and no version is pinned (INV-15): a new Chrome can change the result. The test serves Shelf's own handlers over TLS on two ports of `localhost`, with the files in `cmd/shelf/testdata/view`, and checks that:

- no script in a user's file runs (threat I2). The files are an HTML page and an SVG drawing whose scripts each mark the page, or the drawing's pixels, by themselves. Each one is first opened as a page without Shelf's headers, where every script must run. Then:
  - each is sent `inline`, as HTML or SVG, with the headers of a real response;
  - each is opened at its own viewing link, which is a download;
  - the SVG is shown in the `<img>` of its detailed view, where its pixels must not change;
  - the same HTML under a `.jpg` name, which Shelf sends `inline` as `image/jpeg`, is opened at its own viewing link, and in the `<img>` of its detailed view, which must say that the browser cannot show it;
- a form in such a page does not reach the app, or only with `Origin: null`, which the app refuses (INV-07);
- an app page loads no image from another origin and no script from the files port (INV-06);
- a photo opens from a listing, fits the page and leads back in the same order, a broken one says so, and an SVG draws. The test's output says whether the SVG kept its own styles;
- a small WebM video plays. No MP4 is played: the author checks those on the devices. A text file called `.mp4`, and one called `.mp3`, says that the browser cannot play it, also when it fails before Shelf's script runs. The page of a video loads no script but Shelf's own;
- a seek near the end of a 212 MB sound file, which the test makes up, reaches its position with data ready to play, and the request log's `bytes` add up to less than the file;
- a listing shows thumbnails of JPEG, PNG and GIF files, and a placeholder for each other kind and for a damaged photo, also when the thumbnail fails before Shelf's script runs;
- a folder of 500 photos asks only for the thumbnails near the screen, until it is scrolled;
- the grid shows the same entries as the rows, fits a wide and a narrow window, and stays through a subfolder, a photo and back.

Elsewhere `go test` skips the test, so the script fails unless it ran. **If a script runs, or a form arrives with another `Origin`, stop:** that goes back to the [security review](../_bmad-output/initiative-shelf-v1/review-e02-security-2026-12-29.md#open-questions).

To run it on your machine you need Chrome and a chromedriver of the same version in `PATH`. The script's header lists its settings.

## `deploy/ci/check-dev-stack.sh`

With no argument, it builds and starts `deploy/dev/compose.yaml`. It checks that `https://localhost` answers through the stand-in, that Shelf logs no `ERROR` line and has made its live audit file, that alice sees exactly her folders and the sample files in them, that the sample photo opens from a sorted listing and from a search and loads through its viewing link, whole and as a range, but not through an altered one, that its thumbnail loads twice through the proxy, that an unlisted login gets 403, that each of the two leaves one audit line in the file and one on stdout, that the host ports are bound to 127.0.0.1 only, and that a second container which dials Shelf's app listener with a forged identity header gets connection refused and adds no audit line (threat S1). It then runs `check-release-exclusion.sh` on the stack's own Shelf binary and removes the stack. The stack uses the production image, with `/shelf` as its entrypoint.

`--local` needs no Docker. It runs the release-built Shelf and the stand-in as two processes and makes the same requests, dialling the machine's own address in place of the second container. It also checks that nothing answers on `127.0.0.1`, where `tailscaled` forwards in production. It does not test the Dockerfiles or `compose.yaml`; only the CI job does. Run it before you open a pull request that touches the stack.

## `deploy/ci/check-init.sh`

It runs `deploy/init.sh` against stub programs, with no Docker and no tailnet: signed out, then signed in; already signed in; each setup command failing once; `kill -9` and a plain exit of either program; SIGTERM; and a program that ignores SIGTERM. It is plain `sh`, so `check-image.sh` runs it again under the image's own shell, busybox `ash`. That shell's `wait -n` does not dependably return when the first child ends, so the init does not use it. The script replaces the init's settings by name, and fails if one is gone.

## `deploy/ci/check-publish.sh`

It runs `publish-image.sh` against stubs of `docker` and `gh`, with no Docker and no registry. `edge` must be pushed only when `main` is at the commit, and not when `main` has moved on or its tip cannot be read. `edge` must be the image that was checked. The token must never be on a command line.

## `deploy/ci/check-image.sh`

It builds `deploy/Dockerfile` and runs the image as Unraid does: with the template's own Extra Parameters, the sample config, and a `/config` prepared as [install.md](install.md) says. The stand-in has no part in it. It checks:

- the template (`deploy/unraid/shelf.xml`): bridge network, no port, no variable, every capability dropped, `no-new-privileges`, and mounts that match the sample config; and that the sample config trusts `127.0.0.1` only;
- that every base image is pinned by digest and that the Dockerfile has no BuildKit-only syntax;
- that the Go which built Shelf is the one in `pins.txt`: a base image's digest wins over its tag, so the tag proves nothing;
- the size, at most 150 MB unpacked; X-8 and X-9 and their self-test; and the binary checks on the Shelf binary copied out of the image;
- that every process runs as 99:100 with no capability, that `tailscaled` is in userspace mode, and that the first start logs a sign-in link;
- that a forged login gets "connection refused" from another container, and on `127.0.0.1` inside this one, on both ports, with no audit line (threat S1);
- that Shelf's user cannot write, `chmod`, rename or replace `shelf.toml`, and that `/config` holds only its three entries after a restart (threat E2);
- that Shelf used at most 100 MB;
- that the container ends with code 1 when either process is killed or the config is missing or unsafe, and with code 0 within 10 s of `docker stop`.

Given an image name, it keeps the image under that name if every check passes. `publish` pushes that image.

It needs Docker, and a network: the sign-in link comes from Tailscale's servers, so the `image` and `publish` jobs fail if they are down. Nobody opens the link. What follows the sign-in is covered by `check-init.sh` and by the on-server checks in [install.md](install.md#7-check-it-on-the-server). Without Docker the script still checks the template, the sample config and the Dockerfile, then fails.

## Vendored files

`go test ./web` holds every file in `web/static/` to a SHA-256 in `web/htmx_pin_test.go`, except Shelf's own, which the test lists by name. A new file there fails until it is in one of the two lists.

## The daily scan

`.github/workflows/scan.yml` runs `deploy/ci/scan-image-inputs.sh` every day on `main`, by hand (`gh workflow run scan.yml`), and on a pull request that changes the scan, `pins.txt` or `deploy/Dockerfile`. It is not one of the `gates`: a new flaw in Tailscale must not block a merge that has nothing to do with it.

The script builds Shelf as a release, downloads Tailscale by its pin in `pins.txt`, and runs `govulncheck` on `shelf`, `tailscale` and `tailscaled`. It fails on:

- a flaw in Shelf, or one in Tailscale that is not on the `accepted` list in the script;
- a flaw accepted for the pinned Tailscale that is in neither program: its line is stale, or the scan no longer sees flaws;
- a newer stable Tailscale, while the pinned version has accepted flaws;
- a build, download, scanner or flaw database that does not work.

Accepted flaws are listed in every run. Each is accepted for one Tailscale version, so an update empties the list by itself. To accept another one, the author adds a line to it.

A flaw in Tailscale counts if the program holds one of the functions it is in. One that is only in a module the program uses is printed as a `note`, and is not a failure. The release build of Shelf has no symbol table, so there `govulncheck` counts a flaw anywhere in a module that Shelf uses, the standard library included. The `vuln` gate, which reads the source, says whether Shelf calls it.

When the scan fails on `main`, a second job, the only one that may write issues, runs `deploy/ci/report-scan.sh`. It opens an issue that mentions the author, or comments on the open one if the report has changed. Nothing closes the issue but the author; if the scan still fails, the next run opens a new one. Both scripts have a `--self-test`, which runs on such a pull request.

**Not covered:** the packages of the Alpine base image (busybox, musl, OpenSSL and the rest). That needs another scanner, which would be a new dependency. Only a new base image digest updates them. The scan also reads what `main` would build now, not the published image or the one that is running. And nothing notices if the schedule stops or the `report` job fails: a missing daily run in the Actions tab is the only sign.

## Changing the gates

`.github/workflows/`, `.golangci.yml`, everything under `deploy/ci/` (scripts, fixtures, `pins.txt`), `deploy/Dockerfile` (its digests and checksums are pins), `go.mod`, `go.sum` and `docs/security-invariants.md` are the gates. They come from the pull request under test, so a green run does not prove that a gate change is safe. The author has decided that Shelf's pull requests merge when every check passes, gate changes included. The pull request and the merge report must therefore name every gate that a change removes or loosens. A change to an invariant still needs an ADR that the author reviews. An edit to `.golangci.yml` must also update `golangci_sha256` in `check-lint-gates.sh`; that line in a diff is the signal. In the same way, an edit to `internal/fsroot/landlock_syscall.go` must update `raw_syscall_sha256`.

### Bumping a dependency

A new version of a module already in `pins.txt` changes only `go.mod`, `go.sum` and `pins.txt`:

1. `go get <module>@<version>`, then `go mod tidy`.
2. Copy the new `require` line(s) from `go.mod` and every line of `go.sum` into `pins.txt`, as `require …` and `sum …` lines, and remove the old ones.
3. Run `deploy/ci/check-lint-gates.sh` and `govulncheck ./...`.

A go-toml upgrade also amends the TOML parser ADR (`_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md`), which pins the version. A new module needs its own ADR (INV-15) and an entry in the depguard allow list, which changes `.golangci.yml` and so its hash.

### Bumping Go

The version is in several places, and `check-lint-gates.sh` fails until they agree:

1. The `go` line in `pins.txt`, in `go.mod` and in `deploy/dev/standin/go.mod`.
2. The `golang` tag and digest in `deploy/Dockerfile` and `deploy/dev/standin/Dockerfile`. `check-image.sh` proves that the digest is that Go for the production image only; the stand-in's is held to the same digest.
3. `GO_VERSION` in `ci.yml` and `scan.yml`.
4. The version in the architecture's stack table, which no check reads.

### Bumping Tailscale

`pins.txt` and `deploy/Dockerfile` both hold the address and the SHA-256 of the archive, as published next to it. Change both, the folder name in the Dockerfile's `tar` command, and the version in the architecture's stack table. The fixture `pins-docker-checksum-not-pinned.go.txt` holds the current pin too: the address in its body, and the checksum in its `match=`. The flaws accepted for the old version no longer count: run `deploy/ci/scan-image-inputs.sh`, and take their lines out. Then compare `serve.go`'s header code with the stand-in (stand-in ADR), and check two things the design rests on: `tailscaled` still forwards unhandled tailnet ports to `127.0.0.1` only (threat S1), and the commands and output that `deploy/init.sh` reads are the same.

## Known gaps

These stay open; later stories or reviews should keep them in mind:

- `net.Dial("unix", …)` and `net.Listen("unix", …)` take the network as a string, so lint cannot tell a unix socket from TCP.
- `mime/multipart` and `http.Request.ParseMultipartForm`, `FormValue` and `FormFile` can write temp files outside `fsroot`; uploads (INV-12) must stream with `MultipartReader`.
- Helpers on an `fs.FS` (`fs.ReadFile`, `fs.WalkDir`, `template.ParseFS`) are allowed; the only `fs.FS` values that reach real files come from `os.DirFS` (banned) or `fsroot`.
- The import check reads source text, not the parser's view; it fails closed on any import line outside gofmt form instead of guessing.
