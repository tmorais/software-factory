# ADR-0026 — Default hybrid routing for factoryd

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-17 |
| Deciders | Factory Platform, Security |
| Pillars affected | P03, P04, P08, P12 |
| Amends | ADR-0014 local agent default, ADR-0020 model egress topology |
| Revisit trigger | Any unreviewed push, provider fallback or budget accounting gap |

## Context
The [Orca pilot](../platform/02-orca-hybrid-pilot.md) demonstrated local editing with frontier review on one Console task.
It measured neither reliable factory completion nor cost savings. Factory mode uses Strands (ADR-0010).

## Decision
Use hybrid routing by default for factoryd agent and Auto-Fix attempts.
Keep Temporal activity order intact. Route task text to a tool-free Claude planner, then the task and plan
to a two-turn Ollama writer. Verify an isolated copy of the staged index with ci-runner.
A fresh Claude invocation must approve the verified patch before push. Confirm the commit tree and push by SHA.
Existing post-push checks, risk, policy, kill switch, budget and merge gates remain in force.

Add a dedicated frontier container and Anthropic-only proxy using the existing agent and proxy images.
Only the frontier container receives FACTORY_FRONTIER_API_KEY as ANTHROPIC_API_KEY.
It has no workspace mount. Keep GitHub credentials in factoryd. The local writer uses its existing proxy.
Operators must authorize sending task text and changed lines to Anthropic and disable Ollama cloud access on the host.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Single provider | Simple deployment | Same provider edits and reviews | Retained as explicit http mode |
| Shared model container | Fewer services | Writer shares frontier credentials and egress | Violates role separation |

## Consequences
- Real execution requires GitHub access, Anthropic access, local Ollama and ci-runner. Demos explicitly select fake.
- Frontier calls add latency and cost. Charge each stage and include earlier successful calls when estimating unknown spend.
- Reject missing usage, failed checks, unreviewable patches and any verdict other than APPROVE. No automatic fallback.

## Fitness function
Every hybrid push must match the verified and approved tree. Zero pushes on rejected, killed or over-budget attempts.
Run the [spec 87](../../specs/87-hybrid-routing.md) tests on every change.

## History
2026-12-17 — Proposed for #87.
