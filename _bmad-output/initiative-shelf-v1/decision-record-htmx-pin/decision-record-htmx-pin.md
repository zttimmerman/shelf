---
title: "ADR: Shelf vendors htmx 2.0.11, pinned by SHA-256"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-22"
updated: "2026-12-22"
sources:
  - ../../../docs/security-invariants.md
  - ../threat-model.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - ../decision-record-csp-files-port/decision-record-csp-files-port.md
---

# ADR: Shelf vendors htmx 2.0.11, pinned by SHA-256

## Status

Accepted by the author, 2026-12-22. It answers the "Pinned htmx version" row of the architecture's deferred decisions and covers E01-REQ-02.

## Context

- htmx is a small JavaScript library. It lets server-rendered HTML ask for and swap in fragments of HTML through attributes such as `hx-get`, with no front-end framework. The [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#consistency-conventions) sets the front end as `html/template`, vanilla JS and htmx, served from `/static`, with no inline script or style.
- htmx runs on every app page, on the app origin. A tampered copy could read anything the signed-in user can see. That is the same harm as XSS threat I3 in the [threat model](../threat-model.md). The vendored file is also a build input under INV-15's threat, T5 (tampered release).
- The app page CSP is [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating), as amended by the [files-port CSP record](../decision-record-csp-files-port/decision-record-csp-files-port.md): `script-src 'self'; style-src 'self'`, no `unsafe-inline` and no `unsafe-eval`. htmx's defaults insert an inline `<style>` and allow `eval`, so they need settings.
- htmx is not a Go module, so `go.sum` and `depguard` do not cover it. The pin has to be a file checksum that a test checks.
- npm on 2026-12-22: `latest` is 2.0.11 (published 2026-09-22); `next` is 4.0.2 (published 2026-11-18), a new major line with changed attributes and config.

## Decision drivers

1. One exact file, checked by its hash on every `go test ./...`.
2. Served only by Shelf from `/static`; never fetched from a third party.
3. Works under the INV-06 CSP with no inline script or style and no `eval`.
4. A stable line with current docs, so Shelf code follows documented behaviour.
5. No new tool in the build.

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Vendor htmx 2.0.11, the 2.x line on npm `latest`** | Stable line; settings for this CSP are documented and checked below; 0BSD licence | Shelf must track 2.x security fixes by hand |
| B. Vendor htmx 4.0.2, on npm `next` | Newest | A new major line, not yet `latest`; changed attributes and config, so this record's settings would need checking again |
| C. Load htmx from a CDN | No file in the repo | Breaks `script-src 'self'`; a third party controls code on the app origin; leaks page loads to that third party |
| D. No htmx; vanilla JS only | No third-party code | Shelf writes and maintains its own fragment loading and swapping |

## Decision

We will vendor **htmx 2.0.11**, file `dist/htmx.min.js`, at `web/static/htmx.min.js`.

| Field | Value |
|---|---|
| Release | htmx 2.0.11 (`htmx.org@2.0.11` on npm, tag `v2.0.11` on GitHub) |
| File | `dist/htmx.min.js`, 52,182 bytes |
| **SHA-256** | **`d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`** |
| Licence | 0BSD (Zero-Clause BSD), from the package's `LICENSE` and `package.json` |
| Dependencies | None (`package.json` has no `dependencies`) |

Option A wins because it is the stable line and its CSP settings are checked here. Option C breaks INV-06. Option B can come later through the upgrade procedure below. Option D costs more code for no security gain once the file is pinned.

### Served from `/static` only

- Pages load htmx only as `<script src="/static/htmx.min.js"></script>`.
- Shelf never loads htmx, or any other script or style, from a CDN or any other origin. The CSP `script-src 'self'` also blocks that in the browser.
- The file is embedded in the binary and served from the app origin, as JavaScript, with `X-Content-Type-Options: nosniff`. INV-01 bans `http.FileServer`, so story 1.5 serves the embedded files with its own small handler.

### Settings for the INV-06 CSP

Every app page carries this tag in `<head>`. htmx 2.0.11 reads it when the document is ready (`mergeMetaConfig()` in `ready()`), so its place relative to the htmx script does not matter; by convention Shelf puts it first. It is a `<meta>` tag, not a script, so the CSP allows it. It is a fixed string in the base template, never built from data.

```html
<meta name="htmx-config" content='{"includeIndicatorStyles":false,"allowEval":false,"allowScriptTags":false,"historyCacheSize":0,"selfRequestsOnly":true}'>
```

| Setting | htmx 2.0.11 default | Shelf | Why |
|---|---|---|---|
| `includeIndicatorStyles` | `true` | `false` | The default inserts an inline `<style>` into `<head>`, which `style-src 'self'` blocks. The two indicator rules go in Shelf's static stylesheet instead |
| `allowEval` | `true` | `false` | The CSP has no `unsafe-eval`. With this off, htmx never calls `eval` or `new Function`; it raises `htmx:evalDisallowedError` instead |
| `allowScriptTags` | `true` | `false` | htmx removes `<script>` elements from swapped-in HTML, so a fragment can never carry script |
| `historyCacheSize` | `10` | `0` | htmx 2.0.11 keeps copies of page HTML, with file names, in `sessionStorage`. At 0 it keeps none and clears any old copy. Back and forward fetch the page again |
| `selfRequestsOnly` | `true` | `true` | Already the default. Set it anyway, so a later default change cannot open requests to other origins |
| `inlineScriptNonce`, `inlineStyleNonce` | `''` | `''` (not set) | Shelf uses no nonces; the CSP has none |

The indicator rules for the static stylesheet: the same rules htmx 2.0.11 would insert, with whitespace removed.

```css
.htmx-indicator{opacity:0;visibility:hidden}
.htmx-request .htmx-indicator,.htmx-request.htmx-indicator{opacity:1;visibility:visible;transition:opacity 200ms ease-in}
```

With `allowEval` off, these htmx features do nothing and Shelf must not use them: `hx-on:*` attributes, `hx-vars`, `js:` or `javascript:` values in `hx-vals`, and event filters such as `hx-trigger="click[ctrlKey]"`. Shelf's own handlers go in its `/static` scripts. Swapped-in HTML must not carry `style` attributes either; INV-06 already forbids them.

These behaviours come from reading htmx 2.0.11's `dist/htmx.js` (`insertIndicatorStyles`, `maybeEval`, `normalizeScriptTags`, `saveToHistoryCache`, `getMetaConfig`). They have not yet been run in a browser under the CSP; the Confirmation section covers that.

### The build check (story 1.5 builds it)

A Go test next to the `//go:embed` that holds `web/static`:

```go
// htmxSHA256 is the SHA-256 of htmx 2.0.11 dist/htmx.min.js, from the htmx pin ADR.
const htmxSHA256 = "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717"

func TestVendoredHTMXMatchesPin(t *testing.T) {
	b, err := staticFS.ReadFile("static/htmx.min.js")
	if err != nil {
		t.Fatalf("read vendored htmx: %v", err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != htmxSHA256 {
		t.Fatalf("web/static/htmx.min.js does not match the htmx pin ADR:\n expected SHA-256 %s\n   actual SHA-256 %s", htmxSHA256, got)
	}
}
```

It hashes the embedded bytes, so it checks exactly what the binary serves. It runs in `go test ./...` and needs no new tool. A trial in the scratchpad, with the real file and then with one bit of byte 100 flipped:

```text
ok  	htmxcheck/web	0.002s
```

```text
--- FAIL: TestVendoredHTMXMatchesPin (0.00s)
    htmx_pin_test.go:19: web/static/htmx.min.js does not match the htmx pin ADR:
         expected SHA-256 d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717
           actual SHA-256 eed6d8fbaffbb96cb681e9c27be433904886b9dbe4967c7be3bc6b3a1dc5d344
FAIL
FAIL	htmxcheck/web	0.002s
FAIL
```

## Evidence

Gathered on 2026-12-22.

- **npm:** `https://registry.npmjs.org/htmx.org` gives dist-tags `latest: 2.0.11` and `next: 4.0.2`. Version 2.0.11 was published 2026-09-22 20:20:43 UTC. Its tarball is `https://registry.npmjs.org/htmx.org/-/htmx.org-2.0.11.tgz`, with integrity `sha512-Thx/WtpeOQqSrqBCw/A1cwGJGg4UrVa3+sW0GmrM3p4gJgO89ecH4qtbnyzDDWFvBTqjnIMCgELTNt636dtamA==`. The downloaded tarball's SHA-512 matched that value.
- **GitHub:** release `v2.0.11` of `bigskysoftware/htmx`, published 2026-11-01 23:11:04 UTC, has the asset `htmx.min.js` (52,182 bytes). GitHub lists its digest as `sha256:d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`.
- **Both copies agree:** `package/dist/htmx.min.js` from the npm tarball and the GitHub release asset are byte-identical (`cmp`). `sha256sum` on each gives the hash above.
- The minified file's own `version` field reads `"2.0.11"`.

## Consequences

- **Easier:** pages can use htmx attributes for fragment loading with no inline script, and every test run proves the served file is the pinned one.
- **Harder:** `hx-on`, `hx-vars`, `js:` values and event filters are off the table. The indicator CSS lives in Shelf's stylesheet.
- **Accepted cost:** htmx's history cache is off, so back and forward cost one request each.
- **Residual:** htmx 2.0.11 still writes the current path to `sessionStorage` (`htmx-current-path-for-history`). That path can hold folder and file names. It stays in the browser's tab storage, on the app origin.
- **Follow-up:** Shelf watches htmx 2.x releases and GitHub security advisories; a security fix triggers the upgrade procedure.

### Upgrade procedure

Any change to the vendored file goes through one pull request that:

1. Downloads `dist/htmx.min.js` from the npm tarball and checks the tarball against npm's `integrity`.
2. Downloads the same file from the GitHub release and checks that both copies are byte-identical.
3. Computes the SHA-256, and updates the constant in the test and the Decision table in this record together.
4. Reads the release notes for changed config, defaults or attributes, and re-checks each setting in the table above. A new major version, such as 4.x, needs a new record.
5. Passes `go test ./...` and the CSP checks below.

## Confirmation

- Story 1.5: `TestVendoredHTMXMatchesPin` passes on the vendored file and fails on a changed one.
  Since 2026-12-29 this test is `TestVendoredFilesMatchPins`, and it covers every vendored file.
- Story 1.5: a template test renders each page and fails on any `<script src>` or stylesheet that does not start with `/static/`, and checks the `htmx-config` meta tag matches this record.
- The CSP header test (INV-06) passes unchanged; this record needs no new CSP source.
- E02's browser test loads app pages under the real CSP and fails on any CSP violation, which also covers the htmx settings.

## Links

- Fits [INV-06](../../../docs/security-invariants.md#inv-06--app-pages-strict-csp-safe-templating) as amended by the [files-port CSP record](../decision-record-csp-files-port/decision-record-csp-files-port.md). Supports [INV-15](../../../docs/security-invariants.md#inv-15--dependencies-are-minimal-and-verified).
- Threat I3, and INV-15's threat T5 (tampered release), whose build inputs include this file, in the [threat model](../threat-model.md).
- Front end convention and deferred decisions in the [architecture](../arch-spine-shelf-v1/arch-spine-shelf-v1.md).
- The [TOML parser record](../decision-record-toml-parser/decision-record-toml-parser.md) is the other supply-chain pin for story 1.5.
