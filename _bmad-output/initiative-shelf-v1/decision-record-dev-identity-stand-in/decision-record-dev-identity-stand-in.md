---
title: "ADR: The development identity stand-in is a separate proxy in Shelf's network namespace"
template: decision-record
version: 1.0.0
status: draft
created: "2026-12-23"
updated: "2026-12-23"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ../decision-record-toml-parser/decision-record-toml-parser.md
---

# ADR: The development identity stand-in is a separate proxy in Shelf's network namespace

## Status

Proposed. The author has not reviewed it yet. It answers the "Development stand-in for Tailscale identity" row of the architecture's deferred decisions and covers E01-REQ-03. Story 1.6 builds what it describes. The author's choice of mechanism is the first open question at the end.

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

Option A wins on drivers 1, 2 and 3. Option B fails driver 3 and changes the production sign-in path. Option C fails driver 2. Option D is weaker on driver 4 and adds an image. Option E is not possible without Tailscale.

### What the stand-in does

It is an `httputil.ReverseProxy` with a `Rewrite` function, the same shape as Serve's (`ipn/ipnlocal/serve.go` at v1.106.6, lines 999-1026). For every request it:

1. Starts from a request with `Forwarded` and `X-Forwarded-*` already removed. `ReverseProxy` does this before calling `Rewrite`.
2. Sets `X-Forwarded-Host` to the request's host, `X-Forwarded-Proto: https`, and `X-Forwarded-For` to the client's address, as `addProxyForwardedHeaders` does (lines 1159-1167).
3. Deletes every header whose name, with `_` replaced by `-`, matches one of these case-insensitively, as `delHeaderVariants` does (lines 1170-1177, 1209-1219 and 1238): `Tailscale-User-Login`, `Tailscale-User-Name`, `Tailscale-User-Profile-Pic`, `Tailscale-Funnel-Request`, `Tailscale-Headers-Info`, `Tailscale-App-Capabilities`.
4. Sets `Tailscale-User-Login` and `Tailscale-User-Name` from its own startup settings, never from the client, Q-encoded like `encTailscaleHeaderValue` (lines 1229-1234), and sets `Tailscale-Headers-Info`.
5. Proxies to `http://127.0.0.1:<port>`, as Serve's `expandProxyArg` does (line 1511).

Its settings are environment variables in the compose file: `STANDIN_LOGIN` (required), `STANDIN_NAME`, and the two backend ports. It refuses to start if `STANDIN_LOGIN` is empty or a backend is not `127.0.0.1`. To test another login, such as an unlisted one, the developer changes `STANDIN_LOGIN` and recreates the stand-in. The login never comes from the request, because Serve never takes it from the request either.

It serves HTTPS with a self-signed certificate for `localhost`, made in memory at each start and never stored. So Shelf's `https` origins, its `Secure` and `__Host-` cookies and its `Origin` check work unchanged, and Shelf needs no HTTP mode. The browser asks the developer to accept the certificate once per port.

### Trust path (INV-10)

```mermaid
flowchart LR
  B[Browser on the dev host] -- "https://localhost, :8443" --> H["Host ports, bound to 127.0.0.1"]
  H --> S["Stand-in on the container's own address, :443 and :8443"]
  S -- "http://127.0.0.1:app port, :8443" --> A[Shelf app and files listeners on 127.0.0.1]
  O[Other container on the compose network] -. "app port: connection refused" .-> A
  O -. ":443 and :8443: answered by the stand-in, by design" .-> S
```

*The stand-in and Shelf are two containers that share one network namespace, so `127.0.0.1` is the same for both.*

- Shelf sees every stand-in connection from `127.0.0.1`. The dev config sets `trusted_proxies = ["127.0.0.1"]`, the same value as production. Story 1.5's validation passes unchanged; nothing loosens it.
- Shelf's listeners stay on `127.0.0.1`. Another container that dials Shelf's app port on the container's address gets connection refused, as in production. Ports 443 and 8443 on that address are the stand-in's, so they answer, by design: the files port is reached only through the stand-in, never directly.
- The stand-in listens on the container's non-loopback address, not `0.0.0.0`. Port 8443 on `0.0.0.0` would collide with Shelf's `127.0.0.1:8443`; binding the specific address does not (probe below). So the browser-facing ports match production: the app on 443 and the files port on 8443, and the dev config uses `host = "localhost"` and `files_port = 8443`.
- Compose publishes the two ports on the host's `127.0.0.1` only. The bindings are declared on the `shelf` service, because the stand-in shares its network. From the host, only the developer's machine can reach the stand-in; containers on the compose network can too (see Consequences).
- The stand-in fronts both ports and adds identity headers on both, as Serve does. The files listener ignores them (E01-REQ-08), so the dev stack also exercises that rule.
- The dev config is a normal production config. Any change that makes the dev config need something production refuses breaks this record.

### How production excludes it

- **Source:** the stand-in lives in a nested module, `deploy/dev/standin/`, with its own `go.mod`. `go build ./...`, `go test ./...` and the linters in Shelf's root module do not see it. Shelf's root `go.mod` has no `require` or `replace` for it, so Shelf cannot import it; `go build` refuses with "no required module provides package" (probe below).
- **No workspace:** a `go.work` that uses `./deploy/dev/standin` would let `cmd/shelf` import it with no `require` (probe E below). So no `go.work` is committed, the release build and X-1 run with `GOWORK=off`, and X-0 fails if a `go.work` exists in the repo.
- **No code in Shelf:** Shelf has no build tag, package, flag, route, environment variable or config key for the stand-in. The production binary is the only Shelf binary. The dev stack runs `cmd/shelf` built with the release flags.
- **Image:** the production Dockerfile (story 1.7) builds only `./cmd/shelf`. The root `.dockerignore` lists `deploy/dev/`, so the stand-in's source is not even in the production build context. The stand-in has its own Dockerfile in `deploy/dev/standin/`, with that folder as its build context, used only by the dev compose file.
- **Marker:** the stand-in's source holds the constant `SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION`, printed at its start. Its module path and its `STANDIN_` setting names are also fixed strings. The release checks look for all three in the shipped bytes.

### Fail closed (INV-11)

A production build refuses any config that enables the stand-in. Shelf has no stand-in key at all, so any such key is an unknown key, and Shelf refuses to start and names it ([TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md)). Story 1.6 adds named examples so that a future key cannot slip in quietly: `dev_identity = true`, a `[standin]` table with `login`, and `standin_login`. Shelf also reads no `STANDIN_*` environment variable, so setting one changes nothing.

### Negative tests (story 1.6 builds them)

The release checks are one CI script, `deploy/ci/check-release-exclusion.sh`. It is a script, not a Go test, because running the release binary needs `os/exec`, which Shelf's module forbids (INV-02). It runs on the **release build**: the binary built with the release flags, and from story 1.7, the binary copied out of the production image, not a test build. Each check prints `ok` or `FAIL` with what it found, and the script exits non-zero on any `FAIL`.

| ID | Check | Runs on | Fails when |
|---|---|---|---|
| X-0 no workspace | Look for `go.work` anywhere in the repo, tracked or not | The repo checkout | Any `go.work` file |
| X-1 build graph | `GOWORK=off go list -deps ./cmd/shelf`, with the release environment and flags; an error from `go list` also fails | Shelf's root module | Any package from the stand-in module, or any path containing `standin` |
| X-2 build info | `go version -m` | The release binary | A `dep` or `=>` line names the stand-in module; a `-tags` setting is present; `CGO_ENABLED=0` or `-trimpath` is missing, which means this is not the release build |
| X-3 symbols (supplementary) | `go tool nm` | The release binary | Any symbol from the stand-in module (probe F). **An empty or missing symbol table is a failure, not a pass**. It misses inlined and dropped code, so X-1, X-2 and X-4 carry the requirement |
| X-4 strings | `grep -a` for the marker, the stand-in module path and `STANDIN_` | The release binary | Any match |
| X-5 flags | Run the binary with `-h` and compare the flag names with a committed list | The release binary | A flag not on the list, or any flag containing `standin` or `dev` |
| X-6 config refused | Run the binary with the sample config plus each named stand-in key | The release binary | Exit code 0, a log line that does not name the key, or a listener opening |
| X-7 config refused, unit | `TestConfigRefusesStandInKeys` in `internal/config`, a table test over the same named keys | `go test ./...` | Any example starts, or its error does not name the key |
| X-8 image files | Export the production image's filesystem; list paths and `grep -a` every file for the X-4 strings | The production image | Any path containing `standin` or `deploy/dev`, or any string match |
| X-9 image config | `docker image inspect` on the entrypoint, command, environment, exposed ports and labels | The production image | Any stand-in name or `STANDIN_` |
| X-10 self-test | Copy the repo to a temporary folder and make two wrong builds: (a) a `require` and `replace` for the stand-in and a blank import in `cmd/shelf`; (b) a `go.work` using `./deploy/dev/standin` and the same import, with `go.mod` unchanged. Run X-0 to X-4 on each | Deliberately wrong builds | The script **passes** on either; it must fail and name the stand-in or the `go.work` |

- Story 1.6 builds X-0 to X-7 and X-10. Story 1.7 adds X-8 and X-9 to the script in the same change as its Dockerfile, and runs X-2 to X-6 on the binary copied out of its image. Story 1.6 cannot check an image that does not exist yet.
- **No silent skips:** the script never skips a check without failing. Until story 1.7, X-8 and X-9 are simply not in it; they are never present and skipped. If a check cannot run, for example `go list` errors or `nm` finds no table, that check prints `FAIL`.
- **Routes, a known limit:** no check enumerates routes on the release build. Routes are checked by story 1.5's route-audit test, which runs on the test build. That covers the release build because both are built from the same packages: X-2 shows the release binary used no `-tags` and the release flags, so no file is in one build and not the other, and Shelf's own packages hold no stand-in code (X-1 to X-4). A route added only through a build tag or the stand-in module would fail X-1, X-2 or X-4.
- **Release flags:** if story 1.7 strips the binary with `-ldflags="-s -w"`, X-3 fails by design (probe below). Story 1.7 then either keeps the symbol table or removes X-3 from the script in the same change, with this record amended. X-3 is supplementary, so removing it loses no required check: X-1, X-2 and X-4 still work on a stripped binary.
- The dev stack itself is checked by hand in story 1.6, per its Verify line: sign in as a listed login, then recreate the stand-in with an unlisted login and see 403, then send a forged header from another container to Shelf's app port and see connection refused.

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

What the probes show: no single check is enough. `nm` catches linked code that was not inlined (F) but misses inlined (A) and dropped (C) code. The marker misses code the linker dropped (C). The module checks in X-1 and X-2 catch every wrong build that goes through the stand-in module (A, B, C, F), and X-4 catches them too through the module path. Option B's build tag (D) is caught by the `-tags` setting in X-2 and by the marker in X-4. The workspace build (E) is caught by X-0 and by X-1 erroring with `GOWORK=off`. So the script runs all of them, and X-3 is supplementary.

### Not checked

- No container runtime was available to the probes. Compose's `network_mode: "service:shelf"`, the published ports on the `shelf` service and the image checks X-8 and X-9 have not been run. The shared-port probe ran inside a container, but not under compose.
- The browser flow, with the self-signed certificate and `__Host-` cookies on `https://localhost`, has not been run. Story 1.6 runs it.

## Consequences

- **Easier:** Shelf has one sign-in path and one set of config rules. Story 1.6 tests the real identity code in the dev stack, including underscore variants, Q-encoded names and the files listener ignoring identity.
- **Harder:** a second small program to keep in step with Serve. When the architecture's Tailscale pin changes, its `serve.go` header code is compared again and this record amended.
- **Cost we take on:** in the dev stack, any client that can reach the stand-in's ports is signed in as `STANDIN_LOGIN`. That covers the developer's machine, through the host ports on `127.0.0.1`, and any container on the dev stack's compose network, through ports 443 and 8443 on the container's own address. The stand-in plays the tailnet's part, so this is expected. Shelf's app port still refuses every other container; its files port is reachable only through the stand-in. The dev stack must not join other networks or run other services.
- **For story 1.7:** the compose CI test for E01-REQ-36 (a forged header from another container gets connection refused) runs against the production image, without the stand-in. Against the dev stack, ports 443 and 8443 would answer through the stand-in.
- **Risk:** someone copies the dev compose file to a server. The stand-in then signs in anyone who can reach those host ports. Mitigations: host ports on `127.0.0.1` only, the stand-in prints the marker at each start, and the setup guide says the dev stack is for development only.
- **Risk:** host port 443 needs a Docker daemon that may bind privileged ports. Rootless Docker cannot; then the developer maps other host ports, and the config's origin no longer matches what the browser sees. See the open questions.

## Confirmation

- Story 1.6: `deploy/ci/check-release-exclusion.sh` runs X-0 to X-6 and X-10 in CI on every build; X-7 runs in `go test ./...`. The script fails CI on any `FAIL`.
- Story 1.6: the stand-in's own tests show forged headers in every spelling removed, and refusal to start on an empty login or a non-loopback backend.
- Story 1.6's security review checks that the exclusion checks run on the release build, not only on a test build (the story's high-risk note).
- Story 1.7: X-8 and X-9 join the script with the Dockerfile and run on the production image, and X-2 to X-6 on the binary copied out of it.
- Story 1.5's checks stay as they are: a non-loopback `trusted_proxies` entry and an unknown key each refuse start.

## Open questions

1. **Mechanism.** This record recommends option A. The author chooses between A and the alternatives above.
2. **Rootless Docker and host ports.** If a developer cannot publish host port 443, the browser sees another port and the app origin does not match `host`. One answer is for story 1.5's config schema to carry the public app port as well as `files_port`. Another is that the dev stack needs a Docker daemon that can bind port 443. The evidence here does not settle it; the author and story 1.5 decide.
3. **Stripped release binaries.** Whether story 1.7 keeps the symbol table, which decides whether X-3 stays. X-3 is supplementary, so either answer keeps the required checks X-1, X-2 and X-4.

## Links

- Keeps [INV-10](../../../docs/security-invariants.md#inv-10--proxy-identity-headers-are-trusted-only-from-configured-proxies) and [INV-11](../../../docs/security-invariants.md#inv-11--no-default-credentials-fail-closed-at-startup) unchanged. Needs nothing under [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified). Respects INV-02.
- Threats S1 and S5, and trust boundary TB2, in the [threat model](../threat-model.md).
- AD-2, the `identity` module, the Deployment line and the deferred-decisions row in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- The [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md), whose unknown-key rule is how a production build refuses stand-in keys.
- Built in story 1.6, [A listed account signs in and sees only its permitted folders](../tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders.md). Checked against the config rules of story 1.5, [Shelf starts only from a safe config](../tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config.md).
