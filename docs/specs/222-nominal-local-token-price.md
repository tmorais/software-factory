# Spec 222: Nominal price for local model tokens

| Field | Value |
|---|---|
| Issue | #222 |
| Pillar / ADR | P12 / ADR-0025 |
| Status | Implemented |

## Problem
Local Ollama tokens were priced at 0 USD, so a local run never reached `policy.budget.max_usd` and the per-order caps of
ADR-0025 (P12, spec 49 §6) limited nothing. The budget halt required by spec 49 exit row 8 could not happen.

## Scope
- **In:** local Ollama tokens cost a **nominal** 2 USD per million input tokens and 10 USD per million output tokens,
  the rate this repo's price table uses for `claude-sonnet-5-5`. The choice is recorded on #222 (comments 7951960071
  and 7961865574). Nominal means it counts against budgets; **nothing is billed**. The PR body and Console say so.
- **Out:** the 250 USD monthly cap (#242), a price table in configuration and cache-token pricing (#203), and the
  Ollama context size (#243). Per-order caps and hosted prices do not change.

## Contract
- `ModelConfig.price()` returns `Price(2.0, 10.0)` for every `ollama` model id.
- The agent's `cost_usd` is therefore non-zero for local runs. No field, endpoint or Work Order change.
- PR body cost line: `(nominal local-model price, not money billed)` after a local cost, and
  `(includes a nominal local-model cost, not money billed)` after a hybrid total, which mixes billed and nominal dollars.
- Console: the run's Spend row and the overview's "Agent spend (sampled)" figure say local tokens are priced
  nominally. The read model does not record the provider per run, so the note is shown for every run.

## Behaviour and limits
- Enforcement is after a whole agent invocation (one agent or Auto-Fix step), not mid-run, so one invocation can
  overshoot the cap. It then ends `budget-exceeded`: nothing is pushed, the cost is charged and the Work Order halts.
- In hybrid routing (spec 87) the local implement stage now uses up budget that the frontier review needs, so a run can
  stop before review where it did not before.
- Outside hybrid routing the agent reports `cost_usd` rounded to 4 decimals (all providers, unchanged). A breach of
  less than 0.00005 USD can round back to the cap and end `failed` instead of `halted`. It still does not land.
- Audit events store `cost_usd` with 2 decimals and no "nominal" label (unchanged): W1 is recorded as 0.03 and
  anything under half a cent as 0.00. The Console timeline shows these attributes, and the stats and agent-runs spend
  totals sum the `agent.completed` ones.
- The `budget exceeded: spent $x of $y` reason (also posted as a PR comment) does not say "nominal": the workflow does
  not know the provider. For a local run those dollars are nominal.
- Runs recorded before this change keep their 0 cost. A running agent image keeps the old price until rebuilt.

## The caps against rehearsal token counts
Taken from the Ollama log on 2026-12-22, with the whole prompt counted on every call:

| Work Order | Outcome | Calls | Tokens in / out | Nominal cost |
|---|---|---|---|---|
| W1 `wo-2026-900111` | landed | 7 | 8,415 / 895 | about 0.026 USD |
| W2 `wo-2026-900102` | landed | 8 | 13,456 / 2,721 | about 0.054 USD |
| W3 `wo-2026-900103` | failed: both attempts cut off by the 4,096-token context limit (#243) | 13 | 19,624 / 7,966 | about 0.119 USD |

| Cap (classes) | Input-only tokens | Output-only tokens | W3 share |
|---|---|---|---|
| 15 USD (`feature`, `refactor`) | 7.5M | 1.5M | 0.8% |
| 8 USD (`bugfix`) | 4M | 0.8M | 1.5% |
| 5 USD (`dependency-upgrade`, `cve-patch`, `flaky-test`) | 2.5M | 0.5M | 2.4% |

These are small sandbox tasks with a 4,096-token context, so real self-hosted orders will cost more. The caps do not
change here; spec 49 §6 recalibrates them after 5 runs. The charge uses the token counts Strands reports from Ollama
(`prompt_eval_count`, `eval_count`). It was not verified here that they equal the log figures above.

## Scenarios

### S222-1: Local usage is charged
- **Given** provider `ollama`
- **When** a run uses 8,415 input and 895 output tokens
- **Then** the response is `completed` with `cost_usd` 0.0258
- **Test level:** unit

### S222-2: A local run over a small cap halts after its first token-spending step
- **Given** a local Work Order with `max_usd` 0.01
- **When** the agent step spends more than that
- **Then** the agent reports `budget-exceeded` with the cost; the Work Order is `halted` with the over-budget reason
  after exactly one agent attempt, with nothing pushed, no PR and no land
- **Test level:** unit (agent), integration (Temporal workflow test environment with the real HTTP runner)

### S222-3: Hosted prices are unchanged
- **Given** the `anthropic` and `bedrock` providers
- **When** a price is read
- **Then** Opus is 4/20, Sonnet 2/10, Haiku 0.10/0.50 (prompts up to 100K tokens; spec 271), an unknown Anthropic id 4/20 and Bedrock 3/15
- **Test level:** unit

### S222-4: Users are told a local cost is nominal
- **Given** a run that used a local model
- **When** the factory writes the PR body, or the Console shows spend
- **Then** the text says the local cost is nominal and not money billed; a hosted PR body is unchanged
- **Test level:** unit

### S222-5: Nominal local cost counts in hybrid routing
- **Given** a hybrid run whose plan and local implement costs use the remaining budget
- **When** verification passes
- **Then** the review is not called, nothing is pushed and the attempt carries both costs
- **Test level:** integration

## Non-functional
No new dependency, network call or AWS use. Tests are model-free.

## Open questions
None.
