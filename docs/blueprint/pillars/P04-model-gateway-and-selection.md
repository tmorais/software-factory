# P04 — Model Gateway & Selection

| Field | Value |
|---|---|
| Accountable | Director, ML Platform |
| Responsible | ML Platform, Factory Platform |
| Consulted | FinOps, Security Engineering, Legal/Procurement |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0005, P12, P13 |

## 1. What this pillar decides
The single path every agent uses to reach a model, how models are routed per task, how fallback and rate limits work,
and how tiers and defaults are set.

## 2. Signals from the sources
- **Uber:** Model Gateway enforces budgets; interactive mode lets engineers choose tiers ($ / $$ / $$$); managed mode picks the
  best-value model from UberBench; moving up a tier needs manager approval; experimentation has a separate top-model budget;
  token tactics: code-mode tool calls, self-compacting context, longer cache lifetime, harness defaults. ~50% lower cost per
  session on the same model from June to August.
- **AI-DLC:** Provider setup belongs to the harness; `aidlc config providers` can apply Amazon Bedrock settings. Recommends
  capable reasoning models.
- **AWS:** Amazon Bedrock (multi-provider); AgentCore Gateway adds inference routing with ordered model fallback and circuit
  breaking (Oct 2026), per-caller/per-tool/per-model rate limits on requests, tokens and connections (Sep 2026), Bedrock
  Guardrails and third-party guardrails via Policy; AgentCore Harness accepts other providers through LiteLLM/Bedrock Mantle
  and OpenAI-compatible endpoints.

## 3. Drivers and constraints
- **Constraint:** No direct model API keys in harnesses or repos; all traffic through the gateway.
- **Constraint:** Every call is attributable to `{tenant, work_order, principal, harness}`.
- **Driver:** Cost per landed change; latency for interactive use; resilience to provider outages.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P04-D01 | One model entry point: AgentCore Gateway for Bedrock and tools; LiteLLM behind it only for non-Bedrock providers (ADR-0009); `aws` profile only, local calls Anthropic API or Ollama directly (ADR-0014) | Proposed | One-way | High | Non-Bedrock traffic < 5% for 2 quarters (retire LiteLLM) |
| P04-D02 | Three interactive tiers ($/$$/$$$); tier-up via manager approval with auto-expiry | Proposed | Two-way | Medium | H8 killed |
| P04-D03 | Factory mode: default model per work class × language from FactoryBench Pareto frontier | Proposed | Two-way | Medium | H5 killed |
| P04-D04 | Ordered fallback chains per tier with circuit breaking; no silent downgrade below tier floor | Proposed | Two-way | High | — |
| P04-D05 | Prompt caching and context compaction are harness certification requirements | Proposed | Two-way | High | — |

### P04-D02 — Tier policy (initial)

| Tier | Intended use | Approval | Default budget signal |
|---|---|---|---|
| $ | Lint fixes, triage, summarization, simple codemods | None | Unlimited within team budget |
| $$ | Most coding and review work | None | Default for interactive |
| $$$ | Hard design, large refactors, incident analysis | Manager, 30-day expiry | Separate line item |
| Experimentation | New models, frontier evaluation | Factory Platform | Fixed quarterly pool + circuit breaker |

### P04-D04 — Routing and fallback
- Routing key: `work_class × language × tier`. Factory mode resolves the key from the Work Order; interactive from harness.
- Fallback: same capability class first, then next-cheaper within the tier floor; a fallback event is logged and counted.
- Circuit breaker opens on error rate > 5% or p95 latency > 2× baseline for 5 minutes.

## 5. Reference implementation on AWS
- AgentCore Gateway targets: Bedrock model endpoints and, for non-Bedrock providers, LiteLLM on EKS (`factory-control`) as an OpenAI-compatible target; routing and fallback config per key; rate limits per tenant and principal. W0 spike validates the LiteLLM wiring (ADR-0009).
- AgentCore Policy (Cedar) for tier entitlement checks; Bedrock Guardrails for content rules.
- Routing config generated from FactoryBench results (P13) and pushed via IaC (CDK `aws-bedrockagentcore` constructs).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Share of model traffic via gateway | 100% | — | Gateway vs. Bedrock invocation logs |
| Cost per landed change (factory mode) | −20% in 2 quarters | Land rate not lower | Observability + SCM |
| Cache hit rate (input tokens) | ≥ 60% | — | Gateway metrics |
| Fallback events | < 1% of calls | Task success flat during fallback | Gateway |

## 7. Open questions
1. Which providers and model families are approved for which data classes?
2. Do we allow self-hosted open-weight models for $ tier, and who operates them?
3. How do we price tiers internally (showback vs. chargeback)? (P12)

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Gateway live; all pilot harnesses routed; attribution tags | Dir. MLP | MLP | 100% pilot traffic via gateway |
| W1 | Tier policy and approval flow; fallback chains | Dir. MLP | MLP, FIN | Tier-up approvals automated |
| W2 | FactoryBench-driven defaults per class | Dir. MLP | MLP, FP | Defaults set for 5 classes |
| W3 | Continuous re-routing on monthly benchmark refresh | Dir. MLP | MLP | Monthly refresh without manual steps |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | D01 amended |
