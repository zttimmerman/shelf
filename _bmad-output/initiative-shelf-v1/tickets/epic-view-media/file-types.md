# File types Shelf shows

The one list of what each file name extension is sent as, and what the detailed view does with it. It fills in the groups of the security review's [type table](../../review-e02-security-2026-12-29.md#type-table), which sets the rules. The header tests cover every row.

The extension is the part after the last dot, without case. A name with no extension, such as `README`, is not in the table.

| Group | Extension | Sent as | Disposition | Detailed view | From story | Thumbnail |
|---|---|---|---|---|---|---|
| Image | `jpg`, `jpeg` | `image/jpeg` | `inline` | Picture | 1 | yes |
| Image | `png` | `image/png` | `inline` | Picture | 1 | yes |
| Image | `gif` | `image/gif` | `inline` | Picture | 1 | yes, first frame |
| Image | `webp` | `image/webp` | `inline` | Picture | 1 | placeholder |
| Image | `avif` | `image/avif` | `inline` | Picture | 1 | placeholder |
| Image | `bmp` | `image/bmp` | `inline` | Picture | 1 | placeholder |
| SVG | `svg` | `image/svg+xml` | `attachment` | Picture | 1 | placeholder |
| Video | `mp4`, `m4v` | `video/mp4` | `inline` | Player | 2 | placeholder |
| Video | `mov` | `video/quicktime` | `inline` | Player | 2 | placeholder |
| Video | `webm` | `video/webm` | `inline` | Player | 2 | placeholder |
| Audio | `mp3` | `audio/mpeg` | `inline` | Player | 2 | placeholder |
| Audio | `m4a` | `audio/mp4` | `inline` | Player | 2 | placeholder |
| Audio | `aac` | `audio/aac` | `inline` | Player | 2 | placeholder |
| Audio | `wav` | `audio/wav` | `inline` | Player | 2 | placeholder |
| Audio | `flac` | `audio/flac` | `inline` | Player | 2 | placeholder |
| Audio | `ogg`, `oga`, `opus` | `audio/ogg` | `inline` | Player | 2 | placeholder |
| Text | see below | `text/plain; charset=utf-8`, on the text route only | `inline` | Text frame | 5 | placeholder |
| Everything else, PDF, MKV and HEIC included | any other, or none | `application/octet-stream` | `attachment` | "Shelf cannot show this type" | 1 | placeholder |

**Text extensions:** `txt`, `md`, `rtf`, `log`, `csv`, `tsv`, `json`, `xml`, `yaml`, `yml`, `toml`, `ini`, `conf`, `cfg`, `nfo`, `srt`, `vtt`, `html`, `htm`, `css`, `js`, `sh`, `py`, `go`, `sql`.

- `.ts` is left out: it is a TypeScript file or a video recording, and the name cannot tell which.
- Off the text route, a text file is "everything else": an attachment.
- The text route also takes `svg`, always as `text/plain`, as the [text frame ADR](../../decision-record-text-frame/decision-record-text-frame.md#confirmation) tests. The detailed view of an SVG shows the picture, not its source.
- A browser may not play every file in a listed format. The page then says so (E02-REQ-07).
