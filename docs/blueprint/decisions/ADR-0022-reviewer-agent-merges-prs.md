# ADR-0022 — A reviewer agent reviews and merges every PR

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-13 |
| Deciders | Owner (decision of 2026-12-13), Platform (local profile) |
| Pillars affected | P09 (governance), P15 (autonomy charter), P14 (adoption & change) |
| Revisit trigger | A merged PR is later reverted for a defect the reviewer should have caught, the fitness function fails once, or the reviewer and implementer agents are found to share a blind spot that escaped review |

## Context
- Every PR to `main` waited for the owner to review and merge it. The owner was the bottleneck for work that agents had already planned, implemented and verified.
- The owner decided on 2026-12-13: "From now on, all the merges must be done by a reviewer agent ... I don't want to be accepting PRs no more. Agents must do all the work. Just ask me questions about stacks and other decisions that MUST require human intervention."
- ADR-0021 requires an issue per PR and CI checks, and its wording says the coordinating session never merges. Branch protection (`protect-main`) already requires a PR, squash-only, with 0 approvals, so a merge needs no human approval at the GitHub level.
- This repo is the factory's own control plane. The factory lets an agent land a change in the green lane (autonomy >= A3, assessed risk `low`, within the charter ceiling in `charter.go`). Here the same idea applies to the factory's own repo: an agent lands a change after gates pass. The rule for this repo is set by the owner and recorded in this ADR, not by `charter.go`. `charter.go` governs Work Orders, not this repo's own PRs.
- ADR-0023 is reserved for the Console v1 stack (#41).

## Decision
We will have a reviewer agent, defined in `.claude/agents/pr-reviewer.md`, review and squash-merge every PR, and humans will decide only the escalations that agents cannot own.

- **Independence.** The reviewer never reviews a PR it wrote and is never the agent that implemented it. It starts fresh on each PR, trusts nothing from the implementer's report and re-derives facts with `gh` and `git`. It reads the diff from a saved file, not from terminal output.
- **Merge gates (summary).** All must hold: base is `main` and the PR closes exactly one issue on the Software Factory project with Pillar, ADR and Step set; every required check is green on the reviewed SHA; the diff does only what the issue asks; the AGENTS.md invariants hold (contract, charter ceilings, kill switch, budget, green lane, workflow determinism, tests not weakened, no credentials, AWS optional); new technology or reversed decisions have an ADR and the decision log matches the script output; the test plan shows the required verification (`make lint`, `go test`, `make test-e2e` for `internal/playbook` and `internal/api`, pytest for Python); and the diff has no secrets or generated binaries.
- **Merge mechanics.** One PR at a time. If the branch is behind, `gh pr update-branch`, wait for checks, re-review the new diff and record the new SHA. Merge with `gh pr merge N --squash --delete-branch --match-head-commit <reviewed sha>`, so a push after review cannot slip in. After the merge the reviewer comments `**Reviewed and merged** at <sha>` with a short summary and moves the issue to Done.
- **Escalations (never merged by the agent).** The reviewer comments `**Needs human decision:**`, adds the `needs-human` label and stops, when the PR: introduces a new technology, framework, service or stack not already decided; is a one-way door (charter ceiling, breaking contract, anything an ADR marks one-way or Council); loosens policy, kill switch or budget enforcement; adds or handles credentials or touches deploy or production access; deletes or migrates data destructively; changes the guardrails (`.claude/agents/`, the work-tracking or review rules in AGENTS.md or CLAUDE.md, `.github/workflows/`, the PR template, branch protection or rulesets) unless the issue records an `Owner decision (<date>)` covering that exact change; or has failed review twice (third round).
- Owner decisions are recorded on the issue as `Owner decision (<date>): ...`.
- The coordinating session hands each PR to a fresh reviewer subagent, relays its findings to the implementer and never merges itself.

This amends ADR-0021's "the coordinating session ... never merges": the coordinating session still does not merge, but a reviewer agent does.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Owner merges every PR (status quo) | Human judgment on every change | The owner is the bottleneck; routine PRs get the same attention as risky ones | Owner decision of 2026-12-13 |
| GitHub auto-merge on green checks | No agent needed, fast | No semantic review of scope, invariants or test weakening; green CI can still be a wrong change | Checks do not read intent |
| Reviewer agent (chosen) | Semantic review against the repo's rules, human time kept for real decisions, auditable comment per merge | Same model family as the implementer; needs guardrails | n/a |
| Two-agent review (two reviewers must agree) | Reduces single-reviewer error | Doubles cost and latency; both share the same blind spots anyway | Revisit if the fitness function fails |

## Consequences
- **Positive:** the owner is no longer a merge bottleneck; every merge has a recorded review of the gates; humans see only decisions that need them.
- **Negative / costs:** each PR costs a reviewer run. A reviewer that waits for CI can take up to 20 minutes.
- **Risks and mitigations:**
  - The reviewer is the same model family as the implementer, so blind spots are correlated. Mitigation: fresh context per review, re-derived facts, a written gate list, and the escalation list for high-stakes changes. Revisit with a different model or two-agent review if a defect escapes.
  - The reviewer could approve a weakening of its own guardrails. Mitigation: changes to `.claude/agents/`, AGENTS.md/CLAUDE.md review rules, workflows, the PR template and branch protection escalate to the owner unless the issue records an explicit `Owner decision (<date>)` that covers the exact change. This PR itself escalates under that rule and rests on the owner decision of 2026-12-13.
  - Permission denials stop the flow. The reviewer must stop and report exactly what was denied and must not route around it with another tool, the raw API or another agent.

## Fitness function
Every PR merged after this ADR has a `**Reviewed and merged** at <sha>` comment from the reviewer. No merged PR touches the escalation list without `needs-human` resolved or a recorded owner decision on its issue. Guardrail: zero PRs merged by the author agent.

## Kill criterion (if Experimental)
n/a (Proposed).

## History
- 2026-12-13: proposed. Amends the "never merges" wording of ADR-0021.
- 2026-12-13: ADR-0024 adds reviewer-run full test suite, a spec trace and a committed, sanitized proof of work to the merge gates.
- 2026-12-13: parallel safety (per-PR Postgres port `55000 + N % 1000` and container `rv-pg-<N>`, `COMPOSE_PROJECT_NAME=rv<N>`), sanitize-then-check as a precondition of the proof commit, and owner-only `Owner decision` comments (#59, spec 59).
- 2026-12-23: ADR-0027 adds a ninth merge gate, `security`, from a separate security reviewer; accepting a blocking finding escalates to the owner (#253).
