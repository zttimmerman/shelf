---
title: "ADR: The development identity stand-in is a separate proxy in Shelf's network namespace"
template: decision-record
version: 1.2.0
status: final
created: "2026-12-23"
updated: "2026-12-25"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ../decision-record-toml-parser/decision-record-toml-parser.md
---

# ADR: The development identity stand-in is a separate proxy in Shelf's network namespace

## Status

Accepted by the author, 2026-12-23. The author chose the mechanism (option A, a separate proxy) and answered the questions on ports and stripped binaries, recorded below. The [files-port CSP record](../decision-record-csp-files-port/decision-record-csp-files-port.md) is amended the same day so the app origin is built from `host` and `app_port`. It answers the "Development stand-in for Tailscale identity" row of the architecture's deferred decisions and covers E01-REQ-03. Story 1.6 builds what it describes.

## Context

- In production, Tailscale Serve, inside `tailscaled`, is the only thing that sets identity headers. It proxies to Shelf's listeners on container localhost ([AD-2](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-2--one-tailscale-device-with-a-separate-port-for-files)). Shelf trusts those headers only from a peer in `trusted_proxies` ([INV-10](../../../docs/security-invariants.md#inv-10--proxy-identity-headers-are-trusted-only-from-configured-proxies)).
- Story 1.6 builds a docker-compose development stack that must sign a developer in without a tailnet (E01-REQ-40). Something has to play Serve's part and set the headers.
- Story 1.5 makes Shelf refuse to start when `trusted_proxies` is empty or holds a non-loopback address, and when the config has an unknown key ([TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md)).
- The risk: anything that sets identity headers can claim any identity. If such a path shipped in the production binary or image, it would be a built-in way past sign-in. That is threat S1 (forged identity headers) and S5 (default credentials) in the [threat model](../threat-model.md).
- Shelf's module may not use `os/exec`, tests included (INV-02). So a Go test cannot build or run the release binary. Checks on the release build must live outside Go.

## Decision drivers

1. Shelf runs the same code, and the same config rules, in development as in production. No "dev mode" or plain-HTTP mode inside Shelf.
2. INV-10 holds unchanged: the stand-in reaches Shelf from a loopback address listed in `trusted_proxies`, and story 1.5's refusal of non-loopback entries stays.
3. Production exclusion that a check on the release build can prove, and that does not rest on one build flag being right.
4. The stand-in behaves like Serve at the Tailscale version the architecture pins (1.106.6): it removes client-supplied identity headers, underscore variants included, before setting its own.
5. No new dependency (INV-15).

## Options considered

All facts were gathered on 2026-12-23. The evidence follows below.

| Option | For | Against |
|---|---|---|
| **A. A separate standard-library proxy, in its own Go module, sharing Shelf's network namespace** | Shelf's code and config rules are the same as in production. The stand-in reaches Shelf on `127.0.0.1`, as `tailscaled` does. Its source is outside Shelf's module, so the release build, run with `GOWORK=off`, cannot link it without a `go.mod` change. Mirrors Serve's header code line for line | One more small program to keep in step with Serve. Its ports are reachable from the compose network by design (see Consequences) |
| B. Shelf code in `internal/identity`, behind a build tag | No second program | Puts an identity-injection path inside the `identity` package. Exclusion rests on one `-tags` flag (probe D below). Changes AD-2's sign-in path |
| C. A separate proxy container on the compose network | Easy to wire in compose | Its address is not loopback, so story 1.5 refuses it. Allowing it would loosen that check and weaken S1 |
| D. Caddy or nginx as the proxy | No code to write | A third-party image for about a dozen lines of logic. Removing each identity header and its underscore variants, as Serve does, would rest on proxy config rather than code copied from Serve; not probed here |
| E. Real `tailscaled` | Exactly production | Needs a tailnet and a signed-in device; the story is "without Tailscale" |

## Decision

We will use **option A**: a small proxy, written with the Go standard library only, in its own nested Go module at `deploy/dev/standin/`. Compose runs it with `network_mode: "service:shelf"`, so it shares Shelf's network namespace. A service in that mode cannot declare `ports:`, so the host port bindings sit on the `shelf` service, and the stand-in must be recreated whenever `shelf` is. Shelf contains no stand-in code, flag, route or config key.

The author chose option A on 2026-12-23. It wins on drivers 1, 2 and 3. Option B fails driver 3 and changes the production sign-in path. Option C fails driver 2. Option D is weaker on driver 4 and adds an image. Option E is not possible without Tailscale.

### What the stand-in does

It is an `httputil.ReverseProxy` with a `Rewrite` function, the same shape as Serve's (`ipn/ipnlocal/serve.go` at v1.106.6, lines 999-1026). For every request it:

1. Starts from a request with `Forwarded` and `X-Forwarded-*` already removed. `ReverseProxy` does this before calling `Rewrite`.
2. Sets `X-Forwarded-Host` to the request's host, `X-Forwarded-Proto: https`, and `X-Forwarded-For` to the client's address, as `addProxyForwardedHeaders` does (lines 1159-1167).
3. Deletes every header whose name, with `_` replaced by `-`, matches one of these case-insensitively, as `delHeaderVariants` does (lines 1170-1177, 1209-1219 and 1238): `Tailscale-User-Login`, `Tailscale-User-Name`, `Tailscale-User-Profile-Pic`, `Tailscale-Funnel-Request`, `Tailscale-Headers-Info`, `Tailscale-App-Capabilities`.
4. Sets `Tailscale-User-Login` and `Tailscale-User-Name` from its own startup settings, never from the client, Q-encoded like `encTailscaleHeaderValue` (lines 1229-1234), and sets `Tailscale-Headers-Info`.
5. Keeps the client's `Host` (`r.Out.Host = r.In.Host`), as Serve does for a TCP backend (lines 1014-1019). `SetURL` alone would rewrite it to `127.0.0.1:<port>`.
6. Proxies to `http://127.0.0.1:<port>`, as Serve's `expandProxyArg` does (line 1511).

Its settings are environment variables in the compose file: `STANDIN_LOGIN` (required), `STANDIN_NAME`, the two public ports it listens on (`STANDIN_APP_PORT`, default 443, and `STANDIN_FILES_PORT`, default 8443), the two backend ports, and `STANDIN_BIND`, the address it listens on. When `STANDIN_BIND` is unset, the stand-in uses the container's one non-loopback IPv4 address, read from its network interfaces at start. It refuses to start if `STANDIN_LOGIN` is empty, a backend is not `127.0.0.1`, `STANDIN_BIND` is a loopback or unspecified address (`0.0.0.0`, `::`), or it is unset and the container has no such address or more than one (IPv6, or several networks): then the developer sets it. To test another login, such as an unlisted one, the developer changes `STANDIN_LOGIN` and recreates the stand-in. The login never comes from the request, because Serve never takes it from the request either.

It serves HTTPS with a self-signed certificate for `localhost`, made in memory at each start and never stored. So Shelf's `https` origins, its `Secure` and `__Host-` cookies and its `Origin` check work unchanged, and Shelf needs no HTTP mode. The browser asks the developer to accept the certificate once per port.

### Trust path (INV-10)

```mermaid
flowchart LR
  B[Browser on the dev host] -- "https://localhost, :8443" --> H["Host ports, bound to 127.0.0.1"]
  H --> S["Stand-in on the container's own address, :443 and :8443"]
  S -- "http://127.0.0.1: app listener, files listener" --> A[Shelf app and files listeners on 127.0.0.1]
  O[Other container on the compose network] -. "app listener: connection refused" .-> A
  O -. ":443 and :8443: answered by the stand-in, by design" .-> S
```

*The stand-in and Shelf are two containers that share one network namespace, so `127.0.0.1` is the same for both.*

- Shelf sees every stand-in connection from `127.0.0.1`. The dev config sets `trusted_proxies = ["127.0.0.1"]`, the same value as production. Story 1.5's validation passes unchanged; nothing loosens it.
- Shelf's listeners stay on `127.0.0.1`. Another container that dials Shelf's app listener port on the container's address gets connection refused, as in production. The public ports on that address (`app_port` and `files_port`, 443 and 8443 by default) are the stand-in's, so they answer, by design. Where the files listener shares the `files_port` number, it is reached only through the stand-in, never directly.
- The stand-in listens on the container's non-loopback address, not `0.0.0.0`. Port 8443 on `0.0.0.0` would collide with Shelf's `127.0.0.1:8443`; binding the specific address does not (probe below). By default the browser-facing ports match production: the app on 443 and the files port on 8443, and the dev config uses `host = "localhost"` and `files_port = 8443`, with `app_port` left at its default.
- **Another app port (author's decision, 2026-12-23).** A developer who cannot use port 443, because it is taken or rootless Docker cannot bind it, may use another port. Story 1.5's config gets one optional key, `app_port`, default 443, next to `files_port`. It is the public port of the app origin, the port the browser sees. It is not the app listener's port: story 1.5's ticket already has an "app port" for the listener on `127.0.0.1`, and that value needs a different key name (for example `app_listen_port`), so the two cannot be confused. Story 1.5's existing same-ports rule compares the two listeners; the new rule below compares the two public ports, because the app and files origins must differ (INV-05). The app origin, and the INV-07 `Origin` check, use `host` plus `app_port`. In the dev stack the same number is set in three places: the dev config's `app_port`, `STANDIN_APP_PORT`, and the host binding `127.0.0.1:<port>:<port>`, so the browser, the stand-in and Shelf all see one origin. A mismatch fails closed: Shelf refuses state changes whose `Origin` does not match (INV-07). `files_port` already works the same way if 8443 is taken. Production keeps the default, so this changes nothing on Unraid.
- Compose publishes the two ports on the host's `127.0.0.1` only. The bindings are declared on the `shelf` service, because the stand-in shares its network. From the host, only the developer's machine can reach the stand-in; containers on the compose network can too (see Consequences).
- The stand-in fronts both ports and adds identity headers on both, as Serve does. The files listener ignores them (E01-REQ-08), so the dev stack also exercises that rule.
- The dev config is a normal production config. Any change that makes the dev config need something production refuses breaks this record.

### How production excludes it

- **Source:** the stand-in lives in a nested module, `deploy/dev/standin/`, with its own `go.mod`. `go build ./...`, `go test ./...` and the linters in Shelf's root module do not see it. Shelf's root `go.mod` has no `require` or `replace` for it, so Shelf cannot import it; `go build` refuses with "no required module provides package" (probe below).
- **No workspace:** a `go.work` that uses `./deploy/dev/standin` would let `cmd/shelf` import it with no `require` (probe E below). So no `go.work` is committed, the release build and X-1 run with `GOWORK=off`, and X-0 fails if a `go.work` exists in the repo.
- **No code in Shelf:** Shelf has no build tag, package, flag, route, environment variable or config key for the stand-in. The production binary is the only Shelf binary. The dev stack runs `cmd/shelf` built with the release command and flags.
- **Image:** the production Dockerfile (story 1.7) builds only `./cmd/shelf`. The root `.dockerignore` lists `deploy/dev/`, so the stand-in's source is not even in the production build context. The stand-in has its own Dockerfile in `deploy/dev/standin/`, with that folder as its build context, used only by the dev compose file.
- **The dev stack's Shelf image (story 1.6):** until story 1.7's production Dockerfile exists, story 1.6 adds the root `.dockerignore` and a dev-only Shelf build in `deploy/dev/`, using the repo root as its context and the same release build command. Story 1.7 then points the dev stack at the production Dockerfile and removes the dev-only build. X-2 and X-4 also run on the binary the dev stack uses.
- **Marker:** the stand-in's source holds the constant `SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION`, printed at its start. Its module path and its `STANDIN_` setting names are also fixed strings. The release checks look for all three in the shipped bytes.

### Fail closed (INV-11)

A production build refuses any config that enables the stand-in. Shelf has no stand-in key at all, so any such key is an unknown key, and Shelf refuses to start and names it ([TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md)). Story 1.6 adds named examples so that a future key cannot slip in quietly: `dev_identity = true`, a `[standin]` table with `login`, and `standin_login`. Shelf also reads no `STANDIN_*` environment variable, so setting one changes nothing.

### Negative tests (story 1.6 builds them)

The release checks are one CI script, `deploy/ci/check-release-exclusion.sh`. It is a script, not a Go test, because running the release binary needs `os/exec`, which Shelf's module forbids (INV-02). It runs on the **release build**: the binary built with the release flags, and from story 1.7, the binary copied out of the production image, not a test build. Each check prints `ok` or `FAIL` with what it found, and the script exits non-zero on any `FAIL`.

| ID | Check | Runs on | Fails when |
|---|---|---|---|
| X-0 no workspace | Look for `go.work` anywhere in the repo, tracked or not | The repo checkout | Any `go.work` file |
| X-1 build graph | `GOWORK=off go list -deps ./cmd/shelf`, with the release environment and flags; an error from `go list` also fails | Shelf's root module | Any package from the stand-in module, or any path containing `standin` |
| X-2 build info | `go version -m` | The release binary | A `dep` or `=>` line names the stand-in module; a `-tags` setting is present; `CGO_ENABLED=0` or `-trimpath` is missing, or the binary has a symbol table or DWARF sections, which means this is not the release build (amended 2026-12-25, see [Amendments](#amendments)) |
| X-3 symbols | Not in the script: release binaries are stripped (see Release flags) | — | — |
| X-4 strings | `grep -a` for the marker, the stand-in module path and `STANDIN_` | The release binary | Any match |
| X-5 flags | Run the binary with `-h` and compare the flag names with a committed list | The release binary | A flag not on the list, or any flag containing `standin` or `dev` |
| X-6 config refused | Run the binary with the sample config plus each named stand-in key | The release binary | Exit code 0, a log line that does not name the key, or a listener opening |
| X-7 config refused, unit | `TestConfigRefusesStandInKeys` in `internal/config`, a table test over the same named keys | `go test ./...` | Any example starts, or its error does not name the key |
| X-8 image files | Export the production image's filesystem; list paths and `grep -a` every file for the X-4 strings | The production image | Any path containing `standin` or `deploy/dev`, or any string match |
| X-9 image config | `docker image inspect` on the entrypoint, command, environment, exposed ports and labels | The production image | Any stand-in name or `STANDIN_` |
| X-10 self-test | Copy the repo to a temporary folder and make four wrong builds: (a) a `require` and `replace` for the stand-in and a blank import in `cmd/shelf`; (b) a `go.work` using `./deploy/dev/standin` and the same import, with `go.mod` unchanged, built with the workspace on; (c) a clean tree built with `-tags devstandin`; (d) a clean tree built without `-trimpath` and `-s -w`. Run X-0, X-1, X-2 and X-4 on each binary, and X-5 and X-6 on (a) | Deliberately wrong builds | The script **passes** on any of them; it must fail and name the stand-in, the `go.work`, the tag or the missing flag |

- Story 1.6 builds X-0 to X-2, X-4 to X-7 and X-10. Story 1.7 adds X-8 and X-9 to the script in the same change as its Dockerfile, and runs X-2 and X-4 to X-6 on the binary copied out of its image. Story 1.6 cannot check an image that does not exist yet.
- **No silent skips:** the script never skips a check without failing. Until story 1.7, X-8 and X-9 are simply not in it; they are never present and skipped. If a check cannot run, for example `go list` errors, that check prints `FAIL`. The script runs every check even after one fails, then exits non-zero; the probe script below stopped at the first error (wrong build E), and the real script must not.
- **Routes, a known limit:** no check enumerates routes on the release build. Routes are checked by story 1.5's route-audit test, which runs on the test build. CI runs that test with the release environment (`CGO_ENABLED=0`, the same `GOOS` and `GOARCH`), because files with `//go:build cgo` or `!cgo` would otherwise differ between the builds. With that, both are built from the same files: X-2 shows the release binary used no `-tags` and the release environment, and Shelf's own packages hold no stand-in code (X-1, X-2 and X-4). A route added only through a build tag or the stand-in module would fail X-1, X-2 or X-4.
- **Release flags (decided 2026-12-23, on this record's recommendation):** release binaries are stripped with `-ldflags="-s -w"`, which helps the 60 MB image limit, and the symbol check X-3 is not in the script. On a stripped binary `go tool nm` has nothing to read (probe below), and even with symbols it misses inlined and dropped code (probes A and C). The symbol requirement is carried by X-1 (no stand-in package in the build graph), X-2 (no stand-in module in the build info, which survives stripping) and X-4 (no marker or module path in the bytes), each shown to work on a stripped binary (probe B). X-2 fails if the release flags, `-s -w` included, are missing.
- The dev stack itself is checked by hand in story 1.6, per its Verify line: sign in as a listed login, then recreate the stand-in with an unlisted login and see 403, then send a forged header from another container to Shelf's app listener port and see connection refused. That last case never reaches Shelf, so it writes no audit line; story 1.6's Verify line expects one audit line per attempt and needs that wording changed (see Follow-up for other tickets). A forged header sent from another container to the stand-in's public port is replaced by `STANDIN_LOGIN`, by design.

### Dependencies (INV-15)

None are needed. The prototype imports only the standard library (`go list -deps` below), and its `go.mod` has no `require`. The stand-in is never part of a release, so it does not use a slot in Shelf's dependency cap. CI runs `go vet` and `govulncheck` in its module, and a `depguard` rule there allows only the standard library and denies `os/exec`, so it stays that way. If it ever needs a module, that module gets its own INV-15 record.

## Evidence

The probes live in the scratchpad and are not part of the repo. Go 1.27.5 on linux/amd64.

### Serve's header code at the pinned version

`ipn/ipnlocal/serve.go` from `https://raw.githubusercontent.com/tailscale/tailscale/v1.106.6/`, SHA-256 `75d3d818f4dd65d35394dd6bd70d21201dd13089a49458d233b33901361b870a`. Tag `v1.106.6` points to commit `bd219a1824803eebe7d61aa7454d94c684f2d22d` (GitHub API). The line numbers in the Decision refer to this file.

- `addTailscaleIdentityHeaders` deletes the five identity headers with their variants before anything else. It then returns with no identity for Funnel traffic, traffic from outside the tailnet or the local machine, and tagged devices. Otherwise it sets the login, name, profile picture and info headers.
- `addAppCapabilitiesHeader` deletes `Tailscale-App-Capabilities` with its variants. The stand-in deletes it too and never sets it.
- `delHeaderVariants`' own comment gives the reason for variants: a backend that maps headers to CGI-style names would read `Tailscale_User_Login` as `Tailscale-User-Login`.

### The stand-in prototype

`standin/` holds the prototype, an echo backend on `127.0.0.1` in place of Shelf, and a client sending forged headers. Verbatim output (`go run .`, exit 0):

```text
SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
empty login: stand-in: STANDIN_LOGIN is empty; refusing to start
non-loopback backend: stand-in: backend host must be 127.0.0.1, as in Tailscale Serve
forged identity headers:
  sent Forwarded: for=1.2.3.4
  sent TAILSCALE-USER-NAME: Mallory
  sent Tailscale-App-Capabilities: {"admin":true}
  sent Tailscale-Funnel-Request: ?1
  sent Tailscale-User-Login: mallory@example.com
  sent Tailscale_User_Login: mallory@example.com
  sent Tailscale_User_Profile_Pic: https://evil.example/p.png
  sent X-Forwarded-For: 1.2.3.4
  sent X-Forwarded-Host: evil.example
  sent X-Forwarded-Proto: http
  sent tailscale_user_login: mallory@example.com
  received by backend:
  backend peer: 127.0.0.1:35212
  Tailscale-Headers-Info: https://tailscale.com/s/serve-headers
  Tailscale-User-Login: alice@example.com
  Tailscale-User-Name: =?utf-8?q?Zo=C3=AB_Example?=
  X-Forwarded-For: 127.0.0.1
  X-Forwarded-Host: 127.0.0.1:37443
  X-Forwarded-Proto: https
no identity headers:
  received by backend:
  backend peer: 127.0.0.1:35212
  Tailscale-Headers-Info: https://tailscale.com/s/serve-headers
  Tailscale-User-Login: alice@example.com
  Tailscale-User-Name: =?utf-8?q?Zo=C3=AB_Example?=
  X-Forwarded-For: 127.0.0.1
  X-Forwarded-Host: 127.0.0.1:37443
  X-Forwarded-Proto: https
```

Every forged identity header, in each spelling, is gone, and so are the forged `Forwarded` and `X-Forwarded-*` values. The backend sees only the stand-in's login, from a `127.0.0.1` peer. The display name `Zoë Example` is Q-encoded as Serve would send it.

Dependencies (`go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .`, which prints only non-standard packages):

```text
probe/standin
```

The only non-standard package is the prototype itself. `go list -deps .` lists no `os/exec` or `plugin`, and `go list -m all` lists only `probe/standin`.

### Shared port in one network namespace

Run inside a Docker container, whose own address is `172.17.0.2`. Verbatim output (`go run .`):

```text
listen 127.0.0.1:18443        ok
listen 0.0.0.0:18443          error: listen tcp 0.0.0.0:18443: bind: address already in use
listen 172.17.0.2:18443       ok
```

With Shelf on `127.0.0.1:P`, the stand-in can take the same port on the container's own address, but not on `0.0.0.0`.

### Release exclusion checks

A toy repo, `exclusion/repo`, with module `example.com/shelf`, `cmd/shelf`, `internal/identity`, and a nested module `example.com/shelf/deploy/dev/standin` holding the marker. `exclusion/check-release.sh` is a first version of X-0 to X-4. Builds use `GOWORK=off CGO_ENABLED=0 go build -trimpath -buildvcs=false` unless stated.

`go list ./...` in the root module lists only `example.com/shelf/cmd/shelf` and `example.com/shelf/internal/identity`; the nested module is not part of `./...`.

**Clean build**, symbols kept (exit 0):

```text
ok   go.work: none in the repo
ok   go list -deps: no example.com/shelf/deploy/dev/standin package
ok   go version -m: no example.com/shelf/deploy/dev/standin module
ok   go version -m: no -tags
ok   go tool nm: 5103 symbols, none from example.com/shelf/deploy/dev/standin
ok   grep: no SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
ok   grep: no example.com/shelf/deploy/dev/standin
```

**Clean build, stripped** with `-ldflags="-s -w"` (exit 1). The binary is clean, but `nm` has nothing to read, so X-3 reports a failure instead of a false pass:

```text
ok   go.work: none in the repo
ok   go list -deps: no example.com/shelf/deploy/dev/standin package
ok   go version -m: no example.com/shelf/deploy/dev/standin module
ok   go version -m: no -tags
FAIL go tool nm: no symbol table (reading ../out/shelf-stripped: no symbol section)
ok   grep: no SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
ok   grep: no example.com/shelf/deploy/dev/standin
```

**Wrong build A:** `require` and `replace` added, and `cmd/shelf` calls the stand-in (exit 1). `nm` misses it, because the one small function was inlined; X-1, X-2 and X-4 catch it:

```text
ok   go.work: none in the repo
FAIL go list -deps: example.com/shelf/deploy/dev/standin
FAIL go version -m:  dep example.com/shelf/deploy/dev/standin v0.0.0
ok   go version -m: no -tags
ok   go tool nm: 5103 symbols, none from example.com/shelf/deploy/dev/standin
FAIL grep: binary contains SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
FAIL grep: binary contains example.com/shelf/deploy/dev/standin
```

**Wrong build B:** the same, stripped (exit 1). Build info and strings survive `-s -w`:

```text
ok   go.work: none in the repo
FAIL go list -deps: example.com/shelf/deploy/dev/standin
FAIL go version -m:  dep example.com/shelf/deploy/dev/standin v0.0.0
ok   go version -m: no -tags
FAIL go tool nm: no symbol table (reading ../out/wrong-stripped: no symbol section)
FAIL grep: binary contains SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
FAIL grep: binary contains example.com/shelf/deploy/dev/standin
```

**Wrong build C:** a blank import only, so the linker drops all of its code (exit 1). The build graph (X-1), the build info (X-2) and the module path that build info leaves in the binary (X-4) catch it; `nm` and the marker do not:

```text
ok   go.work: none in the repo
FAIL go list -deps: example.com/shelf/deploy/dev/standin
FAIL go version -m:  dep example.com/shelf/deploy/dev/standin v0.0.0
ok   go version -m: no -tags
ok   go tool nm: 5103 symbols, none from example.com/shelf/deploy/dev/standin
ok   grep: no SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
FAIL grep: binary contains example.com/shelf/deploy/dev/standin
```

**Wrong build D, option B:** the stand-in as a `//go:build devstandin` file in `internal/identity`, built with `-tags devstandin` (exit 1). The `-tags` setting in the build info (X-2) and the marker (X-4) catch it; the module checks cannot, because the code sits in Shelf's own package:

```text
ok   go.work: none in the repo
ok   go list -deps: no example.com/shelf/deploy/dev/standin package
ok   go version -m: no example.com/shelf/deploy/dev/standin module
FAIL go version -m: built with  build -tags=devstandin
ok   go tool nm: 5105 symbols, none from example.com/shelf/deploy/dev/standin
FAIL grep: binary contains SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
ok   grep: no example.com/shelf/deploy/dev/standin
```

**Wrong build E, workspace:** a `go.work` made with `go work init . ./deploy/dev/standin`, a blank import in `cmd/shelf`, and `go.mod` unchanged. A plain `go build`, with the workspace on, succeeds and links the stand-in; `go version -m` on that binary shows:

```text
	dep	example.com/shelf/deploy/dev/standin	(devel)	
```

The script on that binary (exit 2). X-0 finds the `go.work`, and X-1 with `GOWORK=off` cannot resolve the import, so it stops with an error rather than a pass:

```text
FAIL go.work: a workspace file exists in the repo
cmd/shelf/main.go:8:2: no required module provides package example.com/shelf/deploy/dev/standin; to add it:
	go get example.com/shelf/deploy/dev/standin
FAIL go list: error
```

The release build with `GOWORK=off` refuses the same tree (exit 1), with the same "no required module provides package" error.

**Wrong build F, not inlined:** as A, with the stand-in function marked `//go:noinline` (exit 1). Here `nm` catches it too:

```text
ok   go.work: none in the repo
FAIL go list -deps: example.com/shelf/deploy/dev/standin
FAIL go version -m:  dep example.com/shelf/deploy/dev/standin v0.0.0
ok   go version -m: no -tags
FAIL go tool nm:  525780 T example.com/shelf/deploy/dev/standin.Banner
FAIL grep: binary contains SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION
FAIL grep: binary contains example.com/shelf/deploy/dev/standin
```

**Import without `require`:** a blank import of the stand-in in `cmd/shelf`, with the root `go.mod` unchanged:

```text
cmd/shelf/main.go:8:2: no required module provides package example.com/shelf/deploy/dev/standin; to add it:
	go get example.com/shelf/deploy/dev/standin
```

What the probes show: no single check is enough. `nm` catches linked code that was not inlined (F) but misses inlined (A) and dropped (C) code. The marker misses code the linker dropped (C). The module checks in X-1 and X-2 catch every wrong build that goes through the stand-in module (A, B, C, F), and X-4 catches them too through the module path. Option B's build tag (D) is caught by the `-tags` setting in X-2 and by the marker in X-4. The workspace build (E) is caught by X-0 and by X-1 erroring with `GOWORK=off`. So the script runs X-0, X-1, X-2 and X-4 together. The probe script below still ran `nm` (its first version of X-3); since release binaries are stripped, X-3 is left out of the real script.

### Not checked

- No container runtime was available to the probes. Compose's `network_mode: "service:shelf"`, the published ports on the `shelf` service and the image checks X-8 and X-9 have not been run. The shared-port probe ran inside a container, but not under compose.
- The browser flow, with the self-signed certificate and `__Host-` cookies on `https://localhost`, has not been run. Story 1.6 runs it.

## Consequences

- **Easier:** Shelf has one sign-in path and one set of config rules. Story 1.6 tests the real identity code in the dev stack, including underscore variants, Q-encoded names and the files listener ignoring identity.
- **Harder:** a second small program to keep in step with Serve. When the architecture's Tailscale pin changes, its `serve.go` header code is compared again and this record amended.
- **Cost we take on:** in the dev stack, any client that can reach the stand-in's ports is signed in as `STANDIN_LOGIN`. That covers the developer's machine, through the host ports on `127.0.0.1`, and any container on the dev stack's compose network, through the public ports on the container's own address. The stand-in plays the tailnet's part, so this is expected. Shelf's app listener still refuses every other container; the files listener is reachable only through the stand-in. The dev stack must not join other networks or run other services.
- **For story 1.7:** the compose CI test for E01-REQ-36 (a forged header from another container gets connection refused) runs against the production image, without the stand-in. Against the dev stack, the public ports would answer through the stand-in.
- **Risk:** someone copies the dev compose file to a server. The stand-in then signs in anyone who can reach those host ports. Mitigations: host ports on `127.0.0.1` only, the stand-in prints the marker at each start, and the setup guide says the dev stack is for development only.
- **Handled:** host port 443 needs a Docker daemon that may bind privileged ports, which rootless Docker cannot. The developer then uses another port through `app_port` (Trust path, above).

## Confirmation

- Story 1.6: `deploy/ci/check-release-exclusion.sh` runs X-0 to X-2, X-4 to X-6 and X-10 in CI on every build; X-7 runs in `go test ./...`. The script fails CI on any `FAIL`.
- Story 1.6: the stand-in's own tests show forged headers in every spelling removed, and refusal to start on an empty login or a non-loopback backend.
- Story 1.6's security review checks that the exclusion checks run on the release build, not only on a test build (the story's high-risk note).
- Story 1.7: X-8 and X-9 join the script with the Dockerfile and run on the production image, and X-2 and X-4 to X-6 on the binary copied out of it.
- Story 1.5's checks stay as they are: a non-loopback `trusted_proxies` entry and an unknown key each refuse start.
- Story 1.5 adds `app_port` with these tests:
  - `TestConfigAppPort`, a table test: key absent gives 443; `443`, `9443` and `65535` are accepted; `0`, `65536`, `-1` and the string `"9443"` refuse start and name the key; `app_port` equal to `files_port` refuses start.
  - `TestAppOriginUsesAppPort`: with `app_port` absent or 443, the app origin is `https://<host>` with no port, because browsers leave the default port out of `Origin`; with 9443 it is `https://<host>:9443`.
  - `TestOriginCheckUsesAppPort`: with `app_port = 9443`, a POST with `Origin: https://<host>:9443` passes the `Origin` check, and `https://<host>`, `https://<host>:443` and `https://<host>:<files_port>` are refused. With the default, `https://<host>` passes and `https://<host>:9443` is refused.
  - The INV-06 CSP test still shows the files origin built from `files_port` only, whatever `app_port` is.

## Answered questions

Answered by the author on 2026-12-23:

1. **Mechanism:** option A, a separate proxy.
2. **Port 443 unavailable:** the developer may use another port, through the optional `app_port` key that story 1.5 adds (Trust path and Confirmation).
3. **Stripped release binaries:** this record's recommendation was taken: strip them, and leave the symbol check X-3 out (Release flags).

## Follow-up for other tickets

This record sets work that the tickets below do not yet carry. Their tickets need refining before they are built; this change edits no ticket.

- **Story 1.5:** the optional `app_port` key (default 443) and its three tests in Confirmation; a distinct key name for the app listener's port; the config schema contract lists both; the route-audit test runs in CI with `CGO_ENABLED=0`. The [files-port CSP record](../decision-record-csp-files-port/decision-record-csp-files-port.md) says the app origin comes from `host` alone; with `app_port` it comes from `host` plus `app_port`, which needs a short amendment there.
- **Story 1.6:** the stand-in, its module's CI gates (`go vet`, `govulncheck`, a `depguard` rule allowing only the standard library), `deploy/ci/check-release-exclusion.sh` with X-0 to X-2, X-4 to X-7 and X-10, the root `.dockerignore`, the dev-only Shelf build, and the Verify line's audit expectation for the other-container case.
- **Story 1.7:** release flags with `-s -w`; X-8 and X-9 in the script with the Dockerfile; the dev stack moved onto the production Dockerfile; the E01-REQ-36 compose test run on the production image.

## Amendments

- **2026-12-25, X-2 (story 1.11).** `go version -m` never shows `-ldflags` when `-trimpath` is set ([go.dev/issue/52372](https://go.dev/issue/52372)), so X-2 cannot read `-s -w` there. It checks their effect instead: no symbol table (`go tool nm`) and no DWARF section (`readelf`). X-2 gets this, and the exact release build settings, from `deploy/ci/check-release-build.sh --settings`, which leaves out only the reproducibility check. Any other setting that the build info shows, such as `-tags` or `-gcflags`, also fails. Extra `-ldflags`, such as `-X`, do not: the build info hides them, and X-2 passes. Only the rebuild in the full `check-release-build.sh` catches those, and the CI `release` job runs that on the same binary.
- **2026-12-25, settings and story numbers (story 1.11).** The two backend settings are `host:port` values, `STANDIN_APP_BACKEND` (default `127.0.0.1:8080`) and `STANDIN_FILES_BACKEND` (default `127.0.0.1:8443`), so a wrong host can be refused by name. `ReverseProxy` removes only `Forwarded` and `X-Forwarded-For`, `-Host` and `-Proto`, so the stand-in itself deletes every other `X-Forwarded-*` header and the `_` spellings. The work this record gives to story 1.6 was split on 2026-12-23: story 1.11 builds the stand-in, the dev stack and the checks; sign-in stays in story 1.6.
- **2026-12-25, Shelf listens on `127.0.0.2` (story 1.7).** In userspace mode `tailscaled` forwards every tailnet port that Serve does not handle to `127.0.0.1`, so Shelf's listeners moved to `127.0.0.2` (threat S1). The stand-in follows: `STANDIN_APP_BACKEND` defaults to `127.0.0.2:8080` and `STANDIN_FILES_BACKEND` to `127.0.0.2:8443`, and it refuses any other host, `127.0.0.1` included. Read `127.0.0.1` as `127.0.0.2` wherever this record names the address of Shelf's listeners or a backend. The peer address does not change: a connection to `127.0.0.2` still comes from `127.0.0.1`, as Serve's does, so `trusted_proxies` stays `["127.0.0.1"]` and INV-10 holds as written.
- **2026-12-25, production image (story 1.7).** `check-release-exclusion.sh --image` runs X-8 and X-9, and `--image-self-test` shows that they fail on wrong images. X-9 searches the image's whole config, not only the five fields named above. The dev-only Shelf build is gone: the dev stack runs the production image with `/shelf` as its entrypoint, so neither the init nor `tailscaled` starts there. The image limit named under Release flags is now 150 MB.

## Links

- Keeps [INV-10](../../../docs/security-invariants.md#inv-10--proxy-identity-headers-are-trusted-only-from-configured-proxies) and [INV-11](../../../docs/security-invariants.md#inv-11--no-default-credentials-fail-closed-at-startup) unchanged. Needs nothing under [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified). Respects INV-02.
- Threats S1 and S5, and trust boundary TB2, in the [threat model](../threat-model.md).
- AD-2, the `identity` module, the Deployment line and the deferred-decisions row in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- The [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md), whose unknown-key rule is how a production build refuses stand-in keys.
- Built in story 1.6, [A listed account signs in and sees only its permitted folders](../tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md). Checked against the config rules of story 1.5, [Shelf starts only from a safe config](../tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config.md).
