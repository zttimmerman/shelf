---
title: "ADR: Thumbnails are decoded by Go's own decoders, with hard limits"
template: decision-record
version: 1.1.0
status: final
created: "2026-12-29"
updated: "2026-12-30"
sources:
  - ../threat-model.md
  - ../review-e02-security-2026-12-29.md
  - ../arch-spine-shelf-v1/arch-spine-shelf-v1.md
---

# ADR: Thumbnails are decoded by Go's own decoders, with hard limits

## Status

Accepted by the author, 2026-12-29. Amended by the author, 2026-12-30: [larger limits](#amendment-2026-12-30). This record amends trust boundary TB6 in the threat model, and the idle memory limit in the spine. It changes no invariant.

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
| Estimated memory | 500 MB (180 MB before the amendment), worked out from the header before anything is decoded. The estimate counts pixels, components, bits per sample, and a progressive JPEG's saved coefficients. Over it: no decode |
| File size | 300 MB (100 MB before the amendment) |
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
- **Accepted cost:** idle memory can reach about 510 MB while Shelf makes one thumbnail, over the 100 MB limit.
- **Accepted cost:** a refused image, such as an 8-bit PNG over about 120 MP, shows a placeholder.
- **Known limit:** Go checks the time only when it reads more of the file. With the memory limit in place, crafted files overran by under 0.1 s, as measured for the amendment.
- **Residual risk:** a bug in a standard library decoder. `govulncheck` runs on every build, and Go updates carry the fixes.
- **For E03:** one thumbnail decode takes one of the three slots in the shared pool (AD-1), so that thumbnails and playback together stay near 600 MB. With the amendment a slot is not enough for that. E03 must make a large decode wait while something plays, or change the 600 MB.
- **For the story:** the standard library cannot resize an image or read a photo's rotation. Shelf needs a small resizer and a small header parser. The parser reads untrusted bytes, so it gets a fuzz test.

## Amendment, 2026-12-30

The author's own folder of scans got placeholders: PNGs of 98 to 110 MP and up to 270 MB, and progressive JPEGs of 22 MP. The author raised the memory limit to 500 MB and the file size to 300 MB. The time limit, one decode at a time and all the rest stay.

Measured with synthetic files on the development machine, Go 1.27.5, one process for each file:

| File | Size | Peak memory | Time |
|---|---|---|---|
| 110 MP PNG, noisy like a scan | 215 MB | 465 MB | 2.8 s |
| 161 MP JPEG, full color | 57 MB | 499 MB | 3.0 s |
| 22 MP progressive JPEG, full color | 17 MB | 344 MB | 1.0 s |
| 33 MP progressive JPEG, full color | 26 MB | 500 MB | 1.5 s |
| 62 MP PNG, 16-bit, crafted | 1.0 MB | 506 MB | 0.9 s |
| 484 MP PNG, 1-bit, crafted | 0.1 MB | 496 MB | 4.6 s |
| 98 MP gray progressive JPEG, crafted, 200 scans | 0.2 MB | 504 MB | 6.1 s |
| 49 MP progressive JPEG, crafted, 1,000 scans | 0.2 MB | 380 MB | 7.2 s |
| 65 MP progressive JPEG, crafted, 5,000 scans | 0.5 MB | 397 MB | stopped at 10.05 s |
| 98 MP gray progressive JPEG, crafted, 5,000 scans | 0.9 MB | 403 MB | stopped at 10.06 s |

- Memory went back afterwards: 10 to 14 MB was left after each of the first four, where it was looked at.
- **Accepted cost:** a crafted file can now hold the one decode for up to 10 s, where 3.4 s was the slowest seen before. Other new thumbnails wait. Each such file does so once.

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
