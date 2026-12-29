- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config-plan.md`
  summary: The app listener's 404 and 405 answers carry no request ID.
  evidence: `internal/authz` uses `http.NotFound` and ServeMux's own 405, and `web.StaticHandler` its own 404, while 403 and 500 answers use `reqlog.Error`. Noted on story 1.6, which owns E01-REQ-22.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders-plan.md`
  summary: Before E04 adds a change route, a change request with no active session should be refused without signing in.
  evidence: `authz.guard` runs the authorizer before the CSRF guard, so a cross-site form POST, which carries no Lax cookie, would create a session and replace the user's cookie before its 403.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders-plan.md`
  summary: Before E02 audits a files-port request, the files listener must run `identity.Filter`.
  evidence: `identity.SourceIP` trusts `X-Forwarded-For`, and only the app listener removes that header for untrusted peers (`internal/web/web.go`, `internal/content/content.go`).
- source_plan: `_bmad-output/initiative-shelf-v1/plan-a5-publish-what-was-tested.md`
  summary: Running a workflow again on `main` replaces that commit's published `sha-<commit>` image with a new build.
  evidence: The `publish` job builds again, and layer times give the image a new digest, while `docs/install.md` offers the `sha-` tag for staying on one version. It was so before A5. Settle it with signed releases in E05.
