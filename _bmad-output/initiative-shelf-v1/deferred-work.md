- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-dependency-adrs-for-the-toml-parser-and-pinned-htmx-plan.md`
  summary: The threat model has no row for a tampered Go module or vendored front-end file; T5 reads only "Tampered release binary", although INV-15 maps dependency rules to T5.
  evidence: threat-model.md L136 (T5 row, release pipeline check) vs docs/security-invariants.md INV-15 (*Threat:* T5); the story 1.1 ADRs cite T5 for dependency pins.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-starts-only-from-a-safe-config-plan.md`
  summary: The app listener's 404 and 405 answers carry no request ID.
  evidence: `internal/authz` uses `http.NotFound` and ServeMux's own 405, and `web.StaticHandler` its own 404, while 403 and 500 answers use `reqlog.Error`. Noted on story 1.6, which owns E01-REQ-22.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders-plan.md`
  summary: Before E04 adds a change route, a change request with no active session should be refused without signing in.
  evidence: `authz.guard` runs the authorizer before the CSRF guard, so a cross-site form POST, which carries no Lax cookie, would create a session and replace the user's cookie before its 403.

- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-a-listed-account-signs-in-and-sees-only-its-permitted-folders-plan.md`
  summary: Before E02 audits a files-port request, the files listener must run `identity.Filter`.
  evidence: `identity.SourceIP` trusts `X-Forwarded-For`, and only the app listener removes that header for untrusted peers (`internal/web/web.go`, `internal/content/content.go`).
- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-runs-as-one-container-on-unraid-7-plan.md`
  summary: The epic (E01-REQ-37 and its done criteria) and story 1.7 (E01-REQ-37 and its Verification row) still say the image is at most 60 MB; the author raised the limit to 150 MB unpacked on 2026-12-25.
  evidence: The spine, the stand-in ADR and `deploy/ci/check-image.sh` use 150 MB. The build workflow never edits ticket files, so the tickets need the author's or the product owner's edit.

- source_plan: `_bmad-output/initiative-shelf-v1/plan-a5-publish-what-was-tested.md`
  summary: Running a workflow again on `main` replaces that commit's published `sha-<commit>` image with a new build.
  evidence: The `publish` job builds again, and layer times give the image a new digest, while `docs/install.md` offers the `sha-` tag for staying on one version. It was so before A5. Settle it with signed releases in E05.
