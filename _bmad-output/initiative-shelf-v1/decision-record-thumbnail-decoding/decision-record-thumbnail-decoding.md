---
title: "ADR: Thumbnails are decoded by Go's own decoders, with hard limits"
template: decision-record
version: 1.0.0
status: final
created: "2026-12-29"
updated: "2026-12-29"
sources:
  - ../threat-model.md
  - ../review-e02-security-2026-12-29.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
---

# ADR: Thumbnails are decoded by Go's own decoders, with hard limits

## Status

Accepted by the author, 2026-12-29. This record amends trust boundary TB6 in the threat model, and the idle memory limit in the spine. It changes no invariant.

## Context

- TB6 said that untrusted media is parsed only inside the ffmpeg WebAssembly sandbox. That sandbox arrives in E03, and E02 needs thumbnails.
- TB6 exists because ffmpeg is C: a crafted file can corrupt its memory. Go's `image/jpeg`, `image/png` and `image/gif` are memory-safe and part of the standard library.
- What remains is exhaustion (threat D5). Measured on the development server, 2026-12-29, with synthetic files and Go 1.27.5:

| File | Size | Peak memory | Time |
|---|---|---|---|
| 12 MP JPEG | 2.3 MB | 26 MB | 0.08 s |
| 48 MP JPEG | 9.3 MB | 87 MB | 0.3 s |
| 48 MP PNG | 71 MB | 269 MB | 1.0 s |
| 20 MP PNG, 16-bit | 0.26 MB | 171 MB | not measured |
| 12 MP progressive JPEG, crafted, 1,000 scans | 0.10 MB | 181 MB | 3.5 s |
| 49 MP progressive JPEG, crafted, 1,000 scans | 0.36 MB | 725 MB | 14.7 s |
| 256 MP progressive JPEG, crafted | 1.5 MB | 3.8 GB | 2.7 s |

A progressive JPEG needs about five times the memory of a normal one with the same pixels. So a limit on pixels alone does not hold.

## Decision drivers

1. No file can crash Shelf or take it past its memory limits.
2. Listings show photo thumbnails in E02.
3. No new dependency (INV-15).

## Options considered

| Option | For | Against |
|---|---|---|
| **A. Go's own decoders, with limits** | Memory-safe; no dependency; fast | Untrusted images are parsed inside the Shelf process, and a decode has no hard memory cap |
| B. Move thumbnails to E03 | TB6 stays as it was | E02 ships placeholders only |
| C. Bring the sandbox into E02 | A hard memory cap per job | E02 takes on E03's runtime and its ADR, and about 170 MB of memory for the engine |

## Decision

We will decode JPEG, PNG and GIF (first frame) with Go's standard library, inside Shelf, under all of these limits:

| Limit | Value |
|---|---|
| Estimated memory | 180 MB, worked out from the header before anything is decoded. The estimate counts pixels, components, bits per sample, and a progressive JPEG's saved coefficients. Over it: no decode |
| File size | 100 MB |
| Time | 10 s. The decoder reads through a reader that fails when the time is up or the client has gone |
| At once | One decode in the whole process. The others wait, and stop waiting when their client goes |
| A panic in a decoder | Caught inside the job, which then counts as failed |
| A failed or refused file | Remembered in the thumbnail cache, so that no listing tries it again until the file changes |

- The result is a new JPEG, at most 512 pixels on its longer side. It holds none of the original's metadata, so no location.
- Every other format shows a placeholder: WebP, HEIC and video among them. HEIC and video stay inside the sandbox, in E03.
- A new format or decoder in the Shelf process needs a new ADR.

TB6 becomes: "Shelf process ↔ WebAssembly sandbox. Untrusted media is parsed only inside it, except JPEG, PNG and GIF, which Go's standard library decodes for thumbnails under the limits in this ADR."

## Consequences

- **Easier:** E02 delivers thumbnails with no new dependency.
- **Accepted cost:** idle memory can reach about 200 MB while Shelf makes one thumbnail, over the 100 MB limit.
- **Accepted cost:** a refused image, such as a PNG over about 30 MP, shows a placeholder.
- **Known limit:** Go checks the time only when it reads more of the file. With the memory limit in place, I estimate that a crafted file overruns by under 1 s.
- **Residual risk:** a bug in a standard library decoder. `govulncheck` runs on every build, and Go updates carry the fixes.
- **For E03:** one thumbnail decode takes one of the three slots in the shared pool (AD-1), so that thumbnails and playback together stay near 600 MB.
- **For the story:** the standard library cannot resize an image or read a photo's rotation. Shelf needs a small resizer and a small header parser. The parser reads untrusted bytes, so it gets a fuzz test.

## Confirmation

Tests on every build:

- Crafted files that break each limit are refused, or stopped in time, and Shelf keeps serving.
- A header that claims 65,535 × 65,535 pixels allocates no image.
- A decoder that panics gives a failed thumbnail, not a crash.
- A failed file is not decoded a second time.
- The header parser has a fuzz test.

## Links

- Threats D5 and E5 in the [threat model](../threat-model.md). Questions C1 and C2 in the [review](../review-e02-security-2026-12-29.md).
- [AD-1](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-1--repackage-mkv-with-ffmpeg-in-webassembly-delivered-as-hls) and [AD-4](../arch-spine-shelf-v1/arch-spine-shelf-v1.md#ad-4--heic-uses-its-own-webassembly-decoder) keep MKV and HEIC inside the sandbox.
