@AGENTS.md

## Claude Code specifics
- Plan before multi-file changes; name the pillar/ADR the change serves.
- After editing Go, run `make lint` and the narrowest `go test` that covers the change; run `make test-e2e`
  before opening a PR that touches `internal/playbook` or `internal/api`.
- Never edit `docs/blueprint/decisions/decision-log.md` by hand; regenerate it.
- Delegate each work item (one issue, one PR) to a subagent with `model: "sonnet"` (Sonnet 5.5) in an isolated worktree
  when it is self-contained. The main session plans, keeps the project item current (Work tracking in AGENTS.md),
  hands each PR to a fresh `pr-reviewer` subagent (`.claude/agents/pr-reviewer.md`), relays its findings to the
  implementer, never merges itself, and asks the owner only about the escalations listed in that file (ADR-0022).
- In a worktree, if `.codegraph/` exists at the repo root, run `codegraph init -y .` first and pass the worktree
  as `projectPath` to `codegraph_explore`.
- When delegating a feature, the implementer writes or updates its spec first (`docs/specs/`) and sets the project
  Spec field. The coordinator spawns the `pr-reviewer` agent type for every PR (ADR-0024).
