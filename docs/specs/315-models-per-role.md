# Spec 315: plan on Opus 5.6, implement on Sonnet 5.6, and refusals fail closed

| Field | Value |
|---|---|
| Issue | #315 |
| Pillar / ADR | P04 / ADR-0014 |
| Status | Draft |

## Problem
Claude models are split by role (ADR-0014): the frontier plan and review stages move to `claude-opus-5-6`, and the
`anthropic` default used for implementing (`FACTORY_AGENT=http`) moves to `claude-sonnet-5-6`. Both can stop with stop
reason `refusal`, which the agent handler reported as `completed`, so a refused plan could be used as if it were
finished.

## Scope
- **In:** the `anthropic` default model ID; the frontier service's default model in Compose; status `refused` for a run
  whose stop reason is `refusal`.
- **Out:** price rows, budgets, the Ollama default and its nominal price, `FACTORY_MODEL_MAX_TOKENS`, the hybrid
  implement stage (local Ollama, ADR-0026), the Sonnet reviewers, server-side `fallbacks` (the response reports and
  prices the configured model), and how the golden-task runner (spec 258) treats a `refused` attempt.

## Contract
- `FACTORY_MODEL_PROVIDER=anthropic` with `FACTORY_MODEL_ID` unset or empty selects `claude-sonnet-5-6`
  (2.00 / 10.00 USD per million input / output tokens).
- The Compose `frontier` service (plan and review) sets `FACTORY_MODEL_ID` to `FACTORY_FRONTIER_MODEL_ID`, else
  `claude-opus-5-6` (4.00 / 20.00). Opus 5.6 requires 30-day data retention; `claude-opus-5-5`, at the same price,
  suits a zero-retention organization.
- The agent response is a 200 with `status: "refused"` and `cost_usd` when the model's stop reason is `refusal`.
  It is not a 500, which would be retried and pay for the same refusal again. Over budget, `budget-exceeded: …` wins.

## Scenarios
### S315-1: default model
- **Given** provider `anthropic` and no `FACTORY_MODEL_ID`
- **When** the model configuration is read
- **Then** the model is `claude-sonnet-5-6`, priced 2.0 / 10.0
- **Test level:** unit

### S315-2: explicit model
- **Given** an explicit `FACTORY_MODEL_ID`, or `FACTORY_FRONTIER_MODEL_ID` for the frontier service
- **When** the model configuration is read or Compose is rendered
- **Then** that model is selected
- **Test level:** unit

### S315-3: refusal
- **Given** a frontier role (`plan`, `review`) or a single-provider run
- **When** the run stops with `refusal`, even with the text `APPROVE`
- **Then** the response has status `refused`, never `completed`, and carries its cost
- **Test level:** unit

### S315-4: refusal over budget
- **Given** a refused run whose cost exceeds the limit
- **When** the response is built
- **Then** the status is `budget-exceeded: …`
- **Test level:** unit

### S315-5: the factory stops
- **Given** an agent response with status `refused`
- **When** the Go runner reads it
- **Then** the attempt fails non-retryably, carries the cost and nothing is pushed. A hybrid role with an empty summary
  fails as `InvalidHybridResponse` (existing check, also non-retryable); otherwise as `AgentNotCompleted`.
- **Test level:** unit

### S315-6: frontier default
- **Given** no `FACTORY_FRONTIER_MODEL_ID`
- **When** Compose is rendered
- **Then** the frontier service gets `FACTORY_MODEL_ID=claude-opus-5-6`
- **Test level:** unit (skips without Docker)

## Non-functional
No new configuration, telemetry or dependency. Tests use fake models only.

## Open questions
None. Opus 5.6 for plan and review and the implementer pin are settled in the
[owner comment of 2026-12-24 on #315](https://github.com/tmorais/software-factory/issues/315#issuecomment-8031651759).
