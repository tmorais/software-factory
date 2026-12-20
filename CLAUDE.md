@AGENTS.md

## Claude Code specifics
- Plan before multi-file changes; name the pillar/ADR the change serves.
- After editing Go, run `make lint` and the narrowest `go test` that covers the change; run `make test-e2e`
  before opening a PR that touches `internal/playbook` or `internal/api`.
- Never edit `docs/blueprint/decisions/decision-log.md` by hand; regenerate it.
- Start each work item's implementer and every PR's `pr-reviewer` as an Orca worker (Orca workers in AGENTS.md), not the
  Agent tool. The main session plans, keeps the project item current (Work tracking in AGENTS.md), relays reviewer
  findings to the implementer, never merges itself, and asks the owner only about the escalations listed in
  `.claude/agents/pr-reviewer.md` (ADR-0022, ADR-0024).
