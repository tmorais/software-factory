# ADR-0025 — Self-hosting: the factory builds its own features

| Field | Value |
|---|---|
| Status | Experimental |
| Door | Two-way (pillar lead) for `tmorais/software-factory` at A0 to A2. Widening the reviewer-as-gate is one-way (Council approval) |
| Date | 2026-12-13 |
| Deciders | Owner (decisions of 2026-12-13, comment "approved." on #49) |
| Pillars affected | P13 (self-improvement), P15 (promotion evidence), P09 (governance), P12 (cost) |
| Revisit trigger | The cutover fitness function below breaches, a defect escapes the reviewer, or anyone proposes extending the delegation beyond this repo, A2 or the `local` profile |

## Context
- The owner decided on 2026-12-13 (#49) that, once the foundation is done, new features of this repo are built by the factory (Work Order, agent, CI, risk, policy gate, Lander) and no longer by Claude Code subagents.
- Charter ceilings (`internal/workorder/charter.go`): feature and refactor stop at A2, which means an AI-DLC human gate (ADR-0003). Bugfix stops at A3. ADR-0022 already has the `pr-reviewer` agent review and merge every PR to `main`, and both rules apply to a factory-built PR.
- `docs/specs/49-self-hosting.md` holds the contract, the exit criteria, 18 scenarios and the open questions the owner has now answered. This ADR records those answers; the spec holds the detail.
- P13 section 3 asks that no self-modification reaches production without a human-merged PR. ADR-0022 is what "human-merged" means for this repo.

## Decision
We will let the factory build features, refactors and bugfixes of `tmorais/software-factory` on the `local` profile at A2 or below, with the `pr-reviewer` agent standing in for the A2 human gate and the factory's Lander doing the merge.

1. **A2 gate.** The `pr-reviewer` agent stands in for the A2 human gate on self-changes: `feature`, `refactor` and `bugfix`, on `tmorais/software-factory` only. The reviewer decides (`POST /v1/workorders/{id}/decision`, from an allow-listed principal); the Lander merges; the reviewer never merges a factory PR. Extending this to other repos, to A3 or above, or to the `aws` profile stays a Council one-way door.
2. **Model.** The self-hosted implementing agent uses Claude Sonnet 5.6 (`claude-sonnet-5-6`, Anthropic API) through the model gateway ([ADR-0031](ADR-0031-local-model-gateway.md)); planning is done on Opus 5.6 outside the run. The self-hosting check accepts only that provider, model and gateway endpoint, with no fallback in either direction. The reviewer stays a Claude Code subagent on Sonnet.
3. **Budget.** Per Work Order: 15 USD for `feature` and `refactor`, 8 USD for `bugfix`, 5 USD for `dependency-upgrade`, `cve-patch` and `flaky-test`. One active Work Order at a time, recalibrated after 5 runs, no monthly cap yet. The P15-D03 shadow and dwell waiver applies for A0 to A2 on this repo only, conditional on cutover rows 8 and 9 of the spec.
4. **Proofs.** Proofs for factory-built PRs go in a follow-up docs-only PR, and the decision records the `PROOF.md` sha256 as `proof_ref`. Subagent-built PRs keep the in-branch proof commit (ADR-0024).
5. **Accepted as recommended in the spec.** Forbidden paths: the "always" set plus the "first cutover" set (question 3). `intent_ref` through a pointer record under `aidlc/spaces/factory/intents/` (6). `rejected` stays terminal and a superseding Work Order carries `supersedes:wo-...` (7). Order of work: small features first, then bugfix, then refactor, with the first run on `factory-sandbox` (8). The coordinating session triggers the reviewer and never decides or merges (9).

This ADR amends nothing in `charter.go`. Ceilings are unchanged: feature and refactor at A2, bugfix at A3, dependency, CVE, flaky and migration at A4. Self-hosted bugfix starts at A2 and stays there, because the reviewer delegation does not extend to A3.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Keep building with Claude Code subagents | Works today | The factory never proves itself on its own repo; P13 stalls | The owner decided otherwise on #49 |
| Owner posts every A2 decision | No delegation, no charter question | The owner becomes the bottleneck and the gate adds no review the reviewer does not already do | The reviewer already merges every PR under ADR-0022 |
| Reviewer agent as the A2 gate, Lander merges (chosen) | One merge path, Lander re-verifies and checks the kill switch, reviewer stays independent | Reviewer and implementer are different agents, but the reviewer is still an agent | Chosen, scoped to one repo and A2 |
| Reviewer merges factory PRs directly | Simple | Skips the Lander's re-verification and kill-switch check | Rejected in the spec |
| Claude Sonnet 5.6 through the model gateway for the implementing agent (chosen, #324) | Stronger on Go and Temporal code; 30 of 30 trial attempts passed (#251) | API spend, egress to the Anthropic API | Chosen |
| Local Ollama `qwen3.8:27b` for the implementing agent | No spend, no egress | Has not finished a comparable task in reasonable time on the current machine | Replaced in #324 |

## Consequences
- **Positive:** the factory is exercised on real work; the agent loop stops before its next model call once the order's cap is reached (P12, [ADR-0031](ADR-0031-local-model-gateway.md)).
- **Negative / costs:** model calls are billed API spend, and repository content leaves the machine for the Anthropic API, so the run depends on that service and needs a model key and gateway egress. The reviewer and the implementing agent are now both Claude Sonnet models. A factory-built PR needs a second, docs-only PR for its proof. The reviewer is still a model, so its approval is not independent of model error.
- **Risks and mitigations:** a defect passes the reviewer, mitigated by fresh-context review, re-derived facts, the forbidden-paths set (the factory cannot change code that judges, merges, records or kills it), the kill switch and a one-Work-Order-at-a-time limit. The delegation widening unnoticed, mitigated by this ADR naming it a Council one-way door and by the allow-list on the decision endpoint.

## Fitness function
The exit criteria are rows 1 to 10 of "Exit criteria for foundation done" in `docs/specs/49-self-hosting.md`; cutover starts when every row is true on `main` and the owner records `Owner decision (<date>): cutover` on #49. After cutover:
- 100% of factory-landed PRs have a `gate.human-decided` audit event from an allow-listed principal, a `proof_ref` and a squash merge pinned to the decided PR `head_sha`, with the resulting squash commit SHA recorded separately.
- Zero factory-landed PRs touch the guardrail set.
- Count reverts plus red-`main` events per 30 days for each flow. If the subagent baseline (exit row 9) is positive,
  factory-landed changes must have strictly fewer failures. If the measured baseline is zero, only zero failures pass.
  Missing data for either flow makes the comparison unknown and cannot establish a pass.

## Kill criterion (if Experimental)
Any breach of the fitness function, a failed shadow or budget drill, or two consecutive Work Orders on `claude-sonnet-5-6` that fail a class the baseline lands. The subagent flow is then the default again, and this ADR moves to Retired or is superseded. The status moves to Accepted when the owner records the cutover decision.

## History
- 2026-12-13: owner approved in session; owner comment "approved." on #49.
- 2026-12-17 — The [owner confirmed the model and waiver scope](https://github.com/tmorais/software-factory/pull/77#issuecomment-7806275827) on PR #77.
- 2026-12-28: implementing model changed from local Ollama `qwen3.8:27b` to Claude Sonnet 5.6 through the model gateway, proposed in [#324](https://github.com/tmorais/software-factory/issues/324). The owner [answered "Approved"](https://github.com/tmorais/software-factory/issues/324#issuecomment-8164325656) there on 2026-12-28.
