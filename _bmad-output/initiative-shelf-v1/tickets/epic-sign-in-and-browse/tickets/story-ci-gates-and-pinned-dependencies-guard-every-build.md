---
id: 10
type: story
title: "CI gates and pinned dependencies guard every build"
parent: epic-sign-in-and-browse
covers: [E01-REQ-44, E01-REQ-45, E01-REQ-47]
okrs: []
invariants: [INV-01, INV-02, INV-06, INV-15]
context:
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md
  - _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md
  - _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md
  - _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
after: [1]
refined: true
hitl: false
risk: high
---

# CI gates and pinned dependencies guard every build

## Description

The first Go code: Shelf's module, its CI security gates, the two pinned supply-chain inputs from story 1 (go-toml and vendored htmx) and the release build command, so every later story builds and is checked under them. It writes the release build command as a doc.

## Requirements

- **Lint gates:** WHEN code outside `fsroot`, `config` or `state` calls a banned filesystem API, the `forbidigo` CI gate shall fail (INV-01).
- **No exec:** WHEN any package imports `os/exec` or `plugin`, the `depguard` CI gate shall fail (INV-02).
- **Templates:** WHEN code imports `text/template` for HTML or calls `template.HTML(`, the `forbidigo` CI gate shall fail (INV-06).
- **Dependencies:** WHEN a direct dependency outside the allowlist is added, the `depguard` CI gate shall fail (INV-15).
- **Scans:** WHEN `govulncheck` or `gosec` reports an unsuppressed finding, CI shall fail.
- **E01-REQ-44 — Pinned parser:** `go.mod` and `go.sum` shall pin `github.com/pelletier/go-toml/v2` at v2.4.3 with the hashes the TOML parser ADR gives.
- **E01-REQ-44 — Allowlist entry:** The `depguard` allowlist shall name `github.com/pelletier/go-toml/v2` as its only third-party module.
- **E01-REQ-44 — One importer:** WHEN a package other than `internal/config` imports go-toml, the lint gate shall fail.
- **E01-REQ-44 — No lax decode:** WHEN any code calls `toml.Unmarshal`, the `forbidigo` CI gate shall fail.
- **E01-REQ-45 (T5) — htmx pin:** WHEN the embedded `web/static/htmx.min.js` differs from the htmx ADR's SHA-256, `go test ./...` shall fail.
- **E01-REQ-45 — Base template:** Shelf shall render every app page from one base template under `html/template`.
- **E01-REQ-45 — Static origin only:** IF a rendered page loads a script or stylesheet whose URL does not start with `/static/`, THEN the template test shall fail.
- **E01-REQ-45 — htmx settings:** Shelf shall put the htmx ADR's fixed `htmx-config` meta tag in the `<head>` of every app page.
- **E01-REQ-45 — Settings checked:** IF a rendered page lacks the htmx ADR's exact `htmx-config` meta tag, THEN the template test shall fail.
- **E01-REQ-45 — Static handler:** Shelf shall serve the embedded `/static` files through its own handler, never `http.FileServer` (INV-01).
- **E01-REQ-45 — No sniffing:** Shelf shall send each `/static` file with its content type and `X-Content-Type-Options: nosniff`.
- **E01-REQ-45 — Indicator styles:** Shelf's static stylesheet shall hold the two htmx indicator rules the htmx ADR gives.
- **E01-REQ-47 — Release build:** The release build command shall set `CGO_ENABLED=0`, `GOWORK=off`, `-trimpath` and `-ldflags="-s -w"`, with no build tags.
- **E01-REQ-47 — Test environment:** CI shall run `go test ./...`, which holds story 5's route-audit test, with `CGO_ENABLED=0` and the release `GOOS` and `GOARCH`.

## Invariants & Boundaries

- Binding invariants: `INV-01` (filesystem lint ban, no `http.FileServer`), `INV-02` (no exec), `INV-06` (template ban, `/static`-only scripts), `INV-15` (pins, allowlist, scans)
- Threat rows and their negative tests here: T5 (dependency pin, allowlist and vendored htmx checksum only; signed releases stay in E05), E1 (exec ban), I3 (`/static`-only scripts, htmx settings).
- Contract written here: the release build command, as a doc under `docs/`.
- Must not add: config loading, listeners or routes (story 5). The strict decode function is story 5's; this story only pins and fences the parser.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| INV-01, INV-02, INV-06, INV-15 | Fixture files calling `os.Open`; importing `os/exec` or `plugin`; calling `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec`; importing `text/template` for HTML; calling `template.HTML(`; importing a module outside the allowlist | Lint fails on each | CI lint fixture |
| Scans | `govulncheck` and `gosec` in CI | Pass, with a written reason for each suppression | CI gate |
| E01-REQ-45 (T5) | Vendored htmx as shipped; then one byte changed | `TestVendoredHTMXMatchesPin` passes; then fails naming both hashes | CI fixture |
| E01-REQ-44 (T5) | `go.mod`, `go.sum` and `.golangci.yml` | go-toml v2.4.3 with the ADR's two hashes; the only third-party allowlist entry | CI check |
| E01-REQ-44 | Fixture importing go-toml outside `internal/config`; fixture calling `toml.Unmarshal` | Lint fails on each | CI lint fixture |
| E01-REQ-45 (I3) | Page fixture with a script from another origin; a stylesheet not under `/static/`; a missing or altered `htmx-config` tag | Template test fails on each | Template test |
| E01-REQ-45 | GET `/static/htmx.min.js` and the stylesheet through the static handler | 200; JavaScript and CSS content types; `nosniff`; stylesheet holds both indicator rules | Handler test |
| E01-REQ-47 | `go version -m` on the CI release build; the `go test ./...` CI job's environment | `CGO_ENABLED=0`, `-trimpath`, `-s -w`, no `-tags`; tests run with `CGO_ENABLED=0` and the release `GOOS` and `GOARCH` | CI check |

Verify: open a pull request that adds a fixture importing `os/exec`, one that changes a byte of `htmx.min.js` and one that imports go-toml outside `internal/config`, and see CI fail on each; the clean tree passes every gate, and `go version -m` on the release binary shows `CGO_ENABLED=0`, `-trimpath` and `-s -w`.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/epic-sign-in-and-browse.md, section Requirements
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, sections Consistency conventions, Structural seed and operations
- decision — _bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md, sections Pin, `depguard` allowlist entry and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md, sections Decision and Confirmation
- decision — _bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md, section Negative tests (release flags, route-audit environment)
- decision — _bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md, section Rule set (`CGO_ENABLED=0`)
- security — docs/security-invariants.md, INV-01, INV-02, INV-06, INV-15
- security — _bmad-output/initiative-shelf-v1/threat-model.md, section Findings (STRIDE), T5, E1, I3

## Notes

- High risk: one check beyond the criteria — run `bmad-review` with the security lens on the CI config before story 5 starts, since every later story trusts these gates.
- Decision: 2026-12-23 — split from the old story 5 at the author's request; built first, story 5 after it.
- Decision: 2026-12-23 — the author placed the stripped release flags (`-s -w`) in this release build command (E01-REQ-47), not in story 7 as the stand-in ADR's follow-up lists them, because story 11's check X-2 needs the stripped build first.
- The htmx ADR's E02 browser test and the Landlock self-test (story 8) are not here.
