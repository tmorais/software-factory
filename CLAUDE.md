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

## Security review before merge or approval (ADR-0027)

Every PR head, however the change was made, needs a pass from a fresh read-only `security-reviewer` Orca worker
(AGENTS.md, Review and merge) before the `pr-reviewer` merges it or a factory order is approved. Start it first and
pass its dispatch reference and private report path to the reviewer. No pass, a block, or a stale head means hold.

## Route before dispatch (ADR-0025, #161)

Before any mutation, compare trusted factory records with live forge repo,
PR number and full head H. Check Work Order ID, branch and issue linkage
in both directions. A title, branch prefix or PR claim alone proves nothing.
Use the first matching row. Repeat before reviewer action and every retry.
Both factory rows require the same unique local A2 linkage and eligible class.
A publication request missing any required evidence always holds, even if
the order still says awaiting-human. Never route it back to a decision.

| Evidence | Action |
|---|---|
| Failed read, missing expected link, conflicting or multiple matches, stale head or out of scope | Hold |
| Unique matching local tmorais/software-factory feature/refactor/bugfix at A2, order and run both awaiting-human with no decision | Fresh Sonnet Orca pr-reviewer |
| Recorded approval by the trusted reviewer for the same Work Order and PR N, matching live head H and frozen proof digest D | Publication only |
| Other linked state | Hold |
| Confirmed ordinary | Ordinary Orca review |

Hold means stop without writes and escalate. Never default to ordinary on
uncertainty. For the awaiting-human row start a fresh independent Claude Orca worker
in a clean worktree with the Sonnet model explicitly pinned and verified.
Pass trusted .claude/agents/pr-reviewer.md, Work Order ID, repo, PR, H and
decision-only scope in its spec. No implementer reuse or fallback model.
That authorization ends at decision readback.

For Publication only, verify the recorded run decision (by #158's REVIEWER,
approve=true, head_sha=H, proof_ref=D) and the original frozen manifest and
summary bytes. This entry remains available after landing. Give the same
factory reviewer a separate publication-only Orca task spec binding Work
Order, repo, N, H, D and approval reference. Permit only the tracked docs
publication and reconciliation in the reviewer instructions. On retry repeat
this route and resume the matching publication. Never replay a decision.
Never update, push to, enqueue or merge the factory PR. Only the Lander
merges it.
