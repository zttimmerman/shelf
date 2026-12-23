---
title: 'Dependency ADRs for the TOML parser and pinned htmx'
type: chore
ticket: '1'
created: '2026-12-22'
status: built
baseline_revision: '5e5d6421b51876caff3b90fc9b132f8a5ac6124d'
route: full
route_source: auto
risk: medium
review: quick
review_source: pinned
lenses_ran: [quick]
review_loop_iteration: 0
context:
  - docs/security-invariants.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - _bmad-output/initiative-shelf-v1/threat-model.md
  - _bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md
---

<frozen-after-approval reason="human-owned intent — do not modify unless human renegotiates">

## Intent

**Traces:** E01-REQ-01, E01-REQ-02, INV-15

**Problem:** Story 5 cannot add Shelf's first direct Go dependency (a TOML parser) or vendor htmx until accepted INV-15 ADRs name exactly what goes in and how it is checked (threat T5).

**Decision (author, 2026-12-22):** the TOML parser is `github.com/pelletier/go-toml/v2` v2.4.3. The htmx pin is release 2.0.11 (the 2.x line).

**Approach:** Write two decision records in the project's existing ADR format. Back every claim with evidence gathered now: module proxy metadata, `govulncheck` output, a probe run that shows the parser rejecting an unknown key, and a SHA-256 computed from the published htmx file.

## Boundaries & Constraints

**Always:** INV-15: a direct dependency enters only through an accepted ADR and the `depguard` allowlist. Keep the files under `_bmad-output/initiative-shelf-v1/`, as the security invariants require. The htmx settings must fit the amended INV-06 CSP: no inline script or style and no `unsafe-eval`. htmx is served from `/static` only. The allowlist entry names only the chosen module.

**Never:** no Go code, `go.mod`, `.golangci.yml`, vendored htmx file or build check in the repo; story 5 (1.5) builds those. No ADR for the identity stand-in (1.2), Landlock (1.3) or audit rotation (1.4). The probe module lives in the scratchpad and is never committed. Status stays "proposed" until the author accepts; never write "accepted" on the author's behalf.

## I/O & Edge-Case Matrix

| ID | Scenario | Input / State | Expected Output / Behavior | Error Handling |
|----|----------|--------------|---------------------------|----------------|
| E01-REQ-01 | Unknown key | Sample TOML with a misspelt key, decoded strictly by the chosen parser | The ADR shows the probe's verbatim output: an error that names the key | If the parser cannot fail on it, choose another option |
| E01-REQ-01 | Known keys only | Sample TOML matching the struct | The probe decodes it with no error (shown in the ADR) | — |
| E01-REQ-02 | Vendored file differs by one byte | Changed `web/static/htmx.min.js` | The defined check (`go test`) fails and names the expected and actual hash | Described in the ADR; built in 1.5 |
| INV-15 | Supply chain | Chosen module at its exact version | Transitive dependencies, licence, `govulncheck` result and release date recorded with their source | A finding from `govulncheck` blocks the choice |

</frozen-after-approval>

## Code Map

- `_bmad-output/initiative-shelf-v1/decision-record-csp-files-port/decision-record-csp-files-port.md` -- format to copy: frontmatter (`template: decision-record`, `status`, `sources`), then Status, Context, Decision drivers, Options considered, Decision, Consequences, Confirmation, Links.
- `docs/security-invariants.md` -- INV-06 (CSP) and INV-15 (dependency rules). No change.
- `_bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md` -- Config convention (unknown keys are an error), Front end convention (htmx from `/static`), limit of 10 direct dependencies, deferred decisions table. No change.
- Facts gathered on 2026-12-22 (re-check during implementation):
  - `github.com/pelletier/go-toml/v2` v2.4.3, released 2026-07-05: MIT, no `require` in `go.mod`, no `unsafe`, about 8.7k non-test lines, TOML 1.1. `Decoder.DisallowUnknownFields()` returns `*StrictMissingError`.
  - `github.com/BurntSushi/toml` v1.6.0, released 2025-12-18: MIT, no requires, no `unsafe`, about 5.7k lines, TOML 1.1. Unknown keys come only from `MetaData.Undecoded()`, which the caller must check.
  - htmx on npm: `latest` = 2.0.11 (2026-09-22); `next` = 4.0.2 (2026-11-18).

## Tasks & Acceptance

**Execution:**
- [x] scratchpad `tomlprobe/` -- run the strict-decode probe on each candidate, and `govulncheck` on the chosen one; capture the verbatim output -- this is the ADR's evidence.
- [x] scratchpad -- download the chosen htmx `dist/htmx.min.js` from the npm tarball (checked against npm `integrity`) and from the GitHub release, compare them, and compute its SHA-256 -- the pin.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-toml-parser/decision-record-toml-parser.md` -- write the ADR: options table (go-toml v2, BurntSushi, hand-written), decision with exact version, unknown-key evidence, supply-chain facts, `depguard` allowlist entry, status proposed.
- [x] `_bmad-output/initiative-shelf-v1/decision-record-htmx-pin/decision-record-htmx-pin.md` -- write the ADR: release, SHA-256, `/static`-only rule, the checksum test that 1.5 builds, CSP-safe config, upgrade procedure, status proposed.
- [x] Both ADRs -- after the author accepts in review, set status to accepted with the date.

**Acceptance Criteria:**
- E01-REQ-01: The TOML ADR shall name one module, one exact version, and an allowlist entry that names only that module.
- E01-REQ-01: The TOML ADR shall compare at least two parser modules and a hand-written parser.
- E01-REQ-02: The htmx ADR shall name one release and its 64-hex-digit SHA-256 for the exact file to vendor.
- E01-REQ-02: The htmx ADR shall forbid loading htmx from a CDN.
- E01-REQ-02: The htmx ADR shall list each htmx setting needed under the INV-06 CSP.
- WHEN the author accepts an ADR, the ADR shall show status accepted with the date.

## Implementation Notes

- 2026-12-22: both ADRs written with status Proposed (frontmatter `status: draft`, as the threat model uses for unaccepted documents). The last task, setting accepted with the date, waits for the author.
- Facts re-checked: go-toml v2.4.3 and BurntSushi v1.6.0 dates, licences, no `require`, no `unsafe` all match the Code Map. Line counts measured over compiled-in packages (`go list -deps` GoFiles) are 8,008 and 4,385, not the 8.7k and 5.7k first noted; the ADR uses the measured values and says how they were counted.
- go-toml's `StrictMissingError.Error()` is generic; key names come from `Errors[i].Key()`/`Position()`. `String()` quotes nearby config lines, so the ADR tells 1.5 not to log it (INV-14).
- htmx 2.0.11 keeps its history cache in `sessionStorage`, not `localStorage`; `historyCacheSize:0` is in the ADR. Settings were verified by reading `dist/htmx.js`, not in a browser; the ADR says so and points to E02's browser test.
- The GitHub release v2.0.11 shows published 2026-11-01, later than npm's 2026-09-22; the file is byte-identical in both.
- The checksum test was trialled in the scratchpad (`htmxcheck/`): it passes on the real file and fails, naming both hashes, after a one-bit change.

## Plan Change Log

## Review Triage Log

Pass 1 (quick lens), 2026-12-22. Verdicts: high 0, medium 2, low 2, false 2, maybe-false 0.

| # | Finding | Verdict | Route | Evidence / action |
|---|---|---|---|---|
| 1 | htmx 2.0.11 recorded as the author's choice without one | false | reject | The author answered "Sure." to "Should the ADR pin htmx 2.0.11?" after htmx was explained |
| 2 | TOML ADR says go-toml strict mode is the default; it is opt-in (`DisallowUnknownFields`, lax `Unmarshal`) | medium | patch | Confirmed from the reviewer's `unmarshaler.go` citation. Reworded driver and rationale; added a one-decode-function rule |
| 3 | BurntSushi evidence omits the nested-key sample | low | patch | Direct fix: run the sample and add its output |
| 4 | T5 in the threat model is "tampered release binary", not a dependency | medium | patch + defer | INV-15 names T5 as its threat, but the row's wording is about releases. Reworded the ADR mentions; the threat-model wording is deferred |
| 5 | Plan Design Notes say `localStorage` | false | reject | Plan-file text only; the ADR is correct, so no defect in the deliverable |
| 6 | "before the htmx script" ordering is not required by 2.0.11 | low | patch | `mergeMetaConfig()` runs in `ready()`; a direct wording fix |

## Design Notes

- Build check: a Go test in story 1.5 embeds `web/static/htmx.min.js`, hashes it with `crypto/sha256`, and compares the result with a constant equal to the ADR's hash. It runs in `go test ./...`, so it needs no new tool.
- CSP fit for htmx 2: the config goes in `<meta name="htmx-config">` (a meta tag, not a script) with `includeIndicatorStyles:false`, since htmx would otherwise insert an inline `<style>`, and with `allowEval:false` and `allowScriptTags:false`. Indicator CSS goes in the static stylesheet. Consider `historyCacheSize:0`, so page HTML with file names is not kept in `localStorage`.

## Verification

**Commands:**
- `sha256sum <downloaded htmx.min.js>` -- expected: matches the hash in the ADR
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` in the probe -- expected: no vulnerabilities found
- `git status --short` -- expected: only the two ADR files and this plan; no `go.mod` in the repo

**Manual checks (if no CLI):**
- The author reads both ADRs and accepts them, or asks for changes.
