---
id: 4
type: story
title: "Move between files"
parent: epic-view-media
covers: [E02-REQ-46, E02-REQ-47, E02-REQ-48, E02-REQ-49]
okrs: [OKR-1]
invariants: [INV-03, INV-06]
context:
  - _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
  - _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md
  - docs/routes.md
  - docs/security-invariants.md
after: [3]
refined: true
hitl: true
risk: low
---

# Move between files

## Description

From the detailed view, the account moves to the next or previous file that Shelf can show, in the listing's order, by link or by swiping a photo. The author checks swiping on their iPhone.

## Requirements

- **E02-REQ-46 — Next and previous:** The detailed view shall link to the next and previous files that Shelf can show.
- **E02-REQ-46 — Listing's order:** Next and previous shall follow the sort order in the address, or the default order if it holds none.
- **E02-REQ-46 — Skipped entries:** Next and previous shall skip folders, files of a type Shelf cannot show, and names with no valid path.
- **E02-REQ-46 — Order is kept:** WHEN the account moves to another file, Shelf shall keep the sort order and the rows-or-grid choice in the address.
- **E02-REQ-46 — Partial listing:** IF the folder cannot be read in full, THEN the detailed view shall still show the file, with any neighbors it found.
- **E02-REQ-47 — Ends:** WHILE the file is the first or last that Shelf can show, the detailed view shall leave out that link.
- **E02-REQ-48 — Swipe:** WHEN the account swipes left on a photo, the detailed view shall open the next file, and on a right swipe the previous.
- **E02-REQ-48 — Up and down:** WHEN the account drags mainly up or down on a photo, the page shall scroll and not change the file.
- **E02-REQ-49 — Zoomed photo:** WHILE a photo is zoomed in, a swipe shall not change the file.

## Invariants & Boundaries

- Binding invariants: `INV-03` (each file opened is checked again), `INV-06` (no inline script)
- Must not change: every move is an ordinary link to a `/view/` address, so a new tab, reload and the browser's Back work.
- Not here: swiping on a video, whose player uses that drag to seek, or on text, whose frame keeps touches to itself.

## Verification

| Case / ID | Input / Condition | Expected Observable Output | Check Method |
| --- | --- | --- | --- |
| E02-REQ-46 | Photos, a subfolder, a PDF, an MKV and a video, in each sort order | Next and previous match the listing, without the subfolder, PDF and MKV | Table test |
| E02-REQ-46 | Grid, sorted by size: open a photo, Next, then back to the folder | The grid, sorted by size | Integration test |
| E02-REQ-46 | A folder past the listing's limits; a directory read that fails | The file still shows | Negative test |
| E02-REQ-46 (I1) | A neighbor whose link leads out of the folder | It is skipped | Negative test |
| E02-REQ-47 | The first file, the last, and an only file | No previous; no next; neither | Table test |
| E02-REQ-48 | Left, right and mostly vertical drags on a photo | Next; previous; a scroll | Browser test |
| E02-REQ-48, 49 | A folder of photos on the iPhone, one of them zoomed in | Swipes move between files; the zoomed photo only pans | The author, on the iPhone |

Verify: on the author's iPhone, swiping moves through a folder of photos in the listing's order and stops at both ends. A zoomed photo pans without changing the file.

## References

- parent — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/epic-view-media.md, section Requirements
- companion — _bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md
- architecture — _bmad-output/initiative-shelf-v1/arch-spine-shelf-v1/arch-spine-shelf-v1.md, section Consistency conventions (Addresses, Front end, Listing)
- contract — docs/routes.md, section Listings
- security — docs/security-invariants.md, INV-03, INV-06

## Notes

- The author's step: try swiping on the iPhone, also from the screen's edge, where Chrome has its own swipe back. Record the result here.
- Text files are skipped until story 5 lands. The type table decides, so they join with no change here.
