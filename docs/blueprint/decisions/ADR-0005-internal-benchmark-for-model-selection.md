# ADR-0005 — Model selection is driven by an internal benchmark

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way |
| Date | 2026-12-10 |
| Deciders | Dir. ML Platform, Dir. Factory Platform, FinOps |
| Pillars affected | P04, P12, P13 |
| Revisit trigger | H5 kill criterion (internal ranking equals public for 2 quarters) |

## Context
UberBench mines 1,000+ reviewed, merged PRs, rewrites each as a goal (descriptions leak the fix), hides tests that must
fail before and pass after, pins the environment, blocks git history, gates first and then grades with a judge. Findings:
public benchmarks mostly agree on ordering, but Uber's top models are nearly tied on its code while public scores are far
apart, and the same model scores about a third lower on Java/Python than on Go. Managed factory mode picks the best-value
model from the benchmark; interactive mode lets engineers choose tiers.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** FactoryBench runs on a local runner (containers) when AgentCore Evaluations is unavailable; results are reported per model provider (Anthropic API, Ollama, Bedrock) and never mixed.

We will build **FactoryBench** from our own merged changes, per language and work class, and use its Pareto frontier
(score vs. cost per task) to set default models per work class in factory mode. AgentCore Evaluations (batch) runs the
suite; results feed AgentCore Gateway routing configuration.

## Method
1. Mine ≥300 tasks per top language (Wave 1), ≥1,000 overall (Wave 2) from reviewed, merged, non-trivial PRs.
2. Rewrite the PR as a goal; strip the description.
3. Hidden tests must fail before and pass after; pin images; block VCS history.
4. Score = gate (build + hidden tests) × judge grade; a failed gate scores zero.
5. Report per language × work class: pass rate, cost/task, latency, tokens.
6. Refresh monthly; rotate 20% of tasks per quarter to limit contamination.

## Consequences
- **Positive:** Cost-optimal defaults per class; evidence for tier policy; regression detection for harness defaults.
- **Negative:** ~1–2 FTE to maintain; benchmark cannot see a fix better than what shipped (Uber's open question).

## Fitness function
Cost per landed change for factory-mode classes falls ≥20% within 2 quarters with land rate not lower.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
