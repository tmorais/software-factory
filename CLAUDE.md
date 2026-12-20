@AGENTS.md

## Claude Code specifics
- Plan before multi-file changes; name the pillar/ADR the change serves.
- After editing Go, run `make lint` and the narrowest `go test` that covers the change; run `make test-e2e`
  before opening a PR that touches `internal/playbook` or `internal/api`.
- Never edit `docs/blueprint/decisions/decision-log.md` by hand; regenerate it.
- Delegate each self-contained work item (one issue, one PR) to the `implementer` agent
  (`.claude/agents/implementer.md`; `subagent_type: "implementer"`, `isolation: "worktree"`). The main session plans,
  keeps the project item current (Work tracking in AGENTS.md), spawns a fresh `pr-reviewer` subagent
  (`.claude/agents/pr-reviewer.md`) for every PR (ADR-0024), relays its findings to the implementer, never merges
  itself, and asks the owner only about the escalations listed in that file (ADR-0022).
