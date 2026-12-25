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
