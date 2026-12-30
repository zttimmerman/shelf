- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config-plan.md`
  summary: The app listener's 404 and 405 answers carry no request ID.
  evidence: `internal/authz` uses `http.NotFound` and ServeMux's own 405, and `web.StaticHandler` its own 404, while 403 and 500 answers use `reqlog.Error`. Noted on story 1.6, which owns E01-REQ-22.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders-plan.md`
  summary: Before E04 adds a change route, a change request with no active session should be refused without signing in.
  evidence: `authz.guard` runs the authorizer before the CSRF guard, so a cross-site form POST, which carries no Lax cookie, would create a session and replace the user's cookie before its 403.

- source_plan: `_bmad-output/initiative-shelf-v1/plan-a5-publish-what-was-tested.md`
  summary: Running a workflow again on `main` replaces that commit's published `sha-<commit>` image with a new build.
  evidence: The `publish` job builds again, and layer times give the image a new digest, while `docs/install.md` offers the `sha-` tag for staying on one version. It was so before A5. Settle it with signed releases in E05.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-open-a-photo-in-the-detailed-view-plan.md`
  summary: Zero-width characters, line separators (U+2028, U+2029) and runs of spaces inside a name are not marked, so two files can look the same.
  evidence: `shown` in `internal/web/listing.go` marks what E02-REQ-08 names - control and direction characters, and outer spaces. It was so in E01's listings. Marking more is the author's choice, because some scripts and emoji need zero-width joiners.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-open-a-photo-in-the-detailed-view-plan.md`
  summary: Before E04 adds a download, decide whether the saved file's name keeps control and text-direction characters.
  evidence: `disposition` in `internal/content/content.go` sends the real name, so `photo` + U+202E + `gpj.exe` can mislead in a save dialog. No page links to such a file yet; only an SVG opened by its own link is a download.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-open-a-photo-in-the-detailed-view-plan.md`
  summary: Files leave Shelf's container at a third to a half of the speed of the author's Wi-Fi, so the largest 4K films may stutter.
  evidence: Measured by the author on 2026-12-30 with one 258 MiB PNG, from the server to a Mac on the same Wi-Fi. SSH over the LAN 33.5 MB/s, SSH over Unraid's own Tailscale 36.1 MB/s, Shelf through its container's Tailscale 11.6 MiB/s (`curl`) and 19.6 MB/s (browser, from `duration_ms`). `wget` from Shelf's files port inside the container took 0.09 s, so Shelf's code and file access are not the cause. Not separated yet - `tailscaled --tun=userspace-networking`, Serve's HTTPS, and Docker's bridge network. Options - a newer Tailscale or larger UDP buffers; Unraid's own Tailscale (E01-REQ-57), which changes who Shelf trusts for identity (INV-10, threat S1) and needs a security review; NET_ADMIN and /dev/net/tun, which weakens E01-REQ-39. Look at it after story 2.2, with real films.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-play-and-seek-video-and-audio-plan.md`
  summary: Check on real devices that a slow or paused player is not cut off for good behind Tailscale Serve (medium if true, unverified).
  evidence: Shelf's 128 KB send buffer covers only the hop to Serve, whose own buffers may hide a client's progress for over 60 s. Chrome 159 kept a paused song ready for 75 s, but playing on was not tested. The author settles it with a film of over an hour and a pause of a few minutes. The log then says whether Shelf stopped a response.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-play-and-seek-video-and-audio-plan.md`
  summary: An MP4 whose sound the browser cannot play, such as AC-3, E-AC-3 or DTS, plays silently; E03's sound conversion should cover MP4 as well as MKV.
  evidence: The author's 1080p HEVC film with E-AC-3 7.1 (by its file name) played with no sound in Chrome on 2026-12-30. The brief plans to convert unsupported audio, but the PRD names only MKV for it, and Shelf sends every MP4 as it is.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-play-and-seek-video-and-audio-plan.md`
  summary: The detailed view says nothing when a video plays without its sound.
  evidence: The browser reports no error in that case (the film above). A notice needs a sign that works across browsers. Chrome and Safari do not offer the same one, so check that first, and do not warn about a video that has no sound at all.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-view-media/tickets/story-see-thumbnails-in-a-listing-plan.md`
  summary: Cap the thumbnail requests that wait for their turn, and refuse a request with a body on the files port.
  evidence: Each waiting request holds an open file and a connection, with no cap (threat D2). net/http does not notice that a client has left while a declared body is unread, so its decode still runs. It needs a signed-in account, and in v1 only the author's signs in; do it before a wider release. Medium then. A disk read that hangs (unverified on the server) holds the one decode slot, and every new thumbnail waits.
