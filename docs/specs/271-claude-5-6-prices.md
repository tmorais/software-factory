# Spec 271: List prices for the Claude 5.6 models

| Field | Value |
|---|---|
| Issue | #271, #272 |
| Pillar / ADR | P12 / ADR-0014 |
| Status | Implemented |

## Problem
`kit/models.py` listed the 5.5 models only, so Sonnet 5.6 and Opus 5.6 were charged at the fallback for unknown
Anthropic models. Sonnet 5.6 was charged at twice its list price, which would distort the costs of the model trial
(#251).

Claude Haiku 5.5 also has a long-prompt price step. Charging only its lower rate undercounted long prompts against
`max_usd` (#272).

## Scope
- In: list prices for `claude-opus-5-6` and `claude-sonnet-5-6`; a check of the listed prices against the source;
  the long-prompt price of `claude-haiku-5-5` (#272).
- Out: default models, budgets, the local model's nominal price (spec 222), the Bedrock price, prices for other
  models, per-request pricing, and pricing of cache reads and writes.

## Contract
USD per million tokens, first-party API, from <https://platform.claude.com/docs/en/about-claude/pricing>, read
2026-12-23. No environment variable, Work Order field or endpoint changes. In Python, `Price` gains an optional
`long_prompt` step, and `Price.cost` is the one cost formula for finished and failed runs.

| Model ID | Input | Output |
|---|---|---|
| `claude-opus-5-6` | 4.00 | 20.00 |
| `claude-sonnet-5-6` | 2.00 | 10.00 |
| `claude-opus-5-5` | 4.00 | 20.00 |
| `claude-sonnet-5-5` | 2.00 | 10.00 |
| `claude-haiku-5-5`, prompts up to 100,000 tokens | 0.10 | 0.50 |
| `claude-haiku-5-5`, prompts over 100,000 tokens | 0.50 | 2.50 |

## Behaviour and limits
- Neither 5.6 model has a long-prompt price step: the page bills their full context window at the standard rate.
- Haiku 5.5 does have one. The page prices each request by its own prompt length, counting uncached input, cache
  reads and cache writes. The budget guard only sees usage summed over a run. A request cannot exceed 100,000 prompt
  tokens unless the run's total does, so a run whose total is over 100,000 is charged the higher input and output
  rates on all of its tokens, and any other run the lower ones.
- This never charges a long request at the lower rate and is exact for runs that total 100,000 prompt tokens or
  fewer. It overcharges a longer run made of short requests, or of mixed ones, by up to five times. Such a run can
  reach `max_usd` early, and its recorded cost overstates Haiku in the model trial (#251).
- Per-request pricing was not used: the guard is charged `accumulated_usage`, for finished and failed runs alike.
- An unknown Anthropic ID is charged 4.00 / 20.00, not below any price listed here. Models absent from this table that
  cost more than that are undercharged.
- Cache reads and writes count toward the Haiku step but are not themselves charged (the charging is unchanged).
  The agents configure no prompt caching. Enabling it requires pricing cached tokens first.

## Scenarios
### S271-1: The 5.6 models are charged at their list prices
- **Given** the `anthropic` provider
- **When** the price of `claude-opus-5-6` or `claude-sonnet-5-6` is read
- **Then** it is that model's own entry: 4/20 or 2/10
- **Test level:** unit

### S271-2: The unknown-model fallback stays high enough
- **Given** the listed Anthropic prices
- **When** they are compared with the fallback
- **Then** the fallback's input and output prices are each at least the highest listed one
- **Test level:** unit

### S271-3: A Haiku run at the step is charged the lower rate
- **Given** `claude-haiku-5-5` and a run with 100,000 prompt tokens
- **When** its usage is charged, whether the run finished or failed
- **Then** input and output cost 0.10 and 0.50 per million
- **Test level:** unit

### S271-4: A Haiku run over the step is charged the higher rate
- **Given** `claude-haiku-5-5` and a run with 100,001 prompt tokens
- **When** its usage is charged, whether the run finished or failed
- **Then** input and output cost 0.50 and 2.50 per million
- **Test level:** unit

### S271-5: Cached prompt tokens count toward the step
- **Given** `claude-haiku-5-5` and a run whose uncached input is under 100,000 tokens
- **When** cache reads or writes take its prompt total over 100,000
- **Then** its charged input and output use the higher rates, and at exactly 100,000 the lower ones
- **Test level:** unit

### S271-6: Models without a step ignore prompt length
- **Given** an Opus or Sonnet model and a run with 1,000,000 prompt tokens
- **When** its usage is charged
- **Then** it is charged that model's one list price
- **Test level:** unit

## Non-functional
No model or API call, and no key, is needed to test this.

## Open questions
None.
