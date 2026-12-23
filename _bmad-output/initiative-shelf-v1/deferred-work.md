- source_plan: `_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-dependency-adrs-for-the-toml-parser-and-pinned-htmx-plan.md`
  summary: The threat model has no row for a tampered Go module or vendored front-end file; T5 reads only "Tampered release binary", although INV-15 maps dependency rules to T5.
  evidence: threat-model.md L136 (T5 row, release pipeline check) vs docs/security-invariants.md INV-15 (*Threat:* T5); the story 1.1 ADRs cite T5 for dependency pins.
