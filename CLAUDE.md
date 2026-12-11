@AGENTS.md

## Claude Code specifics
- Plan before multi-file changes; name the pillar/ADR the change serves.
- After editing Go, run `make lint` and the narrowest `go test` that covers the change; run `make test-e2e`
  before opening a PR that touches `internal/playbook` or `internal/api`.
- Never edit `docs/blueprint/decisions/decision-log.md` by hand; regenerate it.
