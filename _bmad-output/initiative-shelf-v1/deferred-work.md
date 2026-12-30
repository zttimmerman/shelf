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
