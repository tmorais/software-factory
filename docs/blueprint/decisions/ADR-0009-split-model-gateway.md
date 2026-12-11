# ADR-0009 — Split model gateway: AgentCore Gateway + LiteLLM

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way |
| Date | 2026-12-10 |
| Deciders | Dir. ML Platform, Security Engineering, FinOps |
| Pillars affected | P04, P08, P12 |
| Amends | P04-D01 |
| Revisit trigger | Non-Bedrock traffic < 5% for 2 quarters (retire LiteLLM); or attribution gaps > 2% of spend |

## Context
- AgentCore Gateway provides tool/MCP access, inbound/outbound auth, interceptors, inference routing with ordered fallback and
  circuit breaking, and per-caller/tool/model rate limits; Policy enforces Cedar rules at the gateway.
- Some models the factory may want are not on Bedrock. LiteLLM is an open-source proxy with an OpenAI-compatible API across
  providers, spend tracking and virtual keys.
- Two gateways create two policy and budget points unless designed otherwise.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** there is no gateway. The agent calls the Anthropic API or a host Ollama directly, selected by `FACTORY_MODEL_PROVIDER` (`agents/src/factory_agents/kit/models.py`). Holding an API key in the agent's environment is an explicit local-only exception to the gateway-only rule; budgets are still enforced by the agent's budget guard after every step.

**AgentCore Gateway is the single entry point** for every factory agent and harness: tools, MCP servers and Bedrock models.
**LiteLLM on EKS** serves only non-Bedrock providers. Preferred wiring: LiteLLM sits *behind* AgentCore Gateway as a
custom OpenAI-compatible target, so budgets, attribution and Cedar checks stay in one place. If a W0 spike shows that
wiring is not supported, LiteLLM becomes a second entry with mirrored budgets and identical attribution tags, and a weekly
reconciliation job flags drift.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| AgentCore + Bedrock only | One gateway; least ops | Model choice limited to Bedrock catalog | Limits FactoryBench-driven selection |
| LiteLLM only | Any provider; OSS | We rebuild routing, auth, policy, rate limits that AgentCore provides | Duplicates managed capability |
| **Split by role** | Managed core + provider breadth | Two systems; attribution must be unified | **Chosen** |

## Consequences
- **Positive:** FactoryBench can choose from all providers; managed security and limits for the main path.
- **Negative:** LiteLLM operations; second spend log to reconcile.

## Fitness function
≥ 98% of model spend attributed to Work Order; zero model calls bypassing both gateways.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
