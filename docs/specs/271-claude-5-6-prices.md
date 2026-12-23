# Spec 271: List prices for the Claude 5.6 models

| Field | Value |
|---|---|
| Issue | #271 |
| Pillar / ADR | P12 / ADR-0014 |
| Status | Implemented |

## Problem
`kit/models.py` listed the 5.5 models only, so Sonnet 5.6 and Opus 5.6 were charged at the fallback for unknown
Anthropic models. Sonnet 5.6 was charged at twice its list price, which would distort the costs of the model trial
(#251).

## Scope
- In: list prices for `claude-opus-5-6` and `claude-sonnet-5-6`; a check of the listed prices against the source.
- Out: default models, budgets, the local model's nominal price (spec 222), the Bedrock price, prices for other
  models and per-request pricing of long prompts.

## Contract
USD per million tokens, first-party API, from <https://platform.claude.com/docs/en/about-claude/pricing>, read
2026-12-23. No environment variable, field or endpoint changes.

| Model ID | Input | Output |
|---|---|---|
| `claude-opus-5-6` | 4.00 | 20.00 |
| `claude-sonnet-5-6` | 2.00 | 10.00 |
| `claude-opus-5-5` | 4.00 | 20.00 |
| `claude-sonnet-5-5` | 2.00 | 10.00 |
| `claude-haiku-5-5`, prompts up to 100,000 tokens | 0.10 | 0.50 |

## Behaviour and limits
- Neither 5.6 model has a long-prompt price step: the page bills their full context window at the standard rate.
- Haiku 5.5 does have one. A request whose prompt exceeds 100,000 tokens costs 0.50 / 2.50, which is not modelled, so
  such requests are undercharged. The budget guard sees usage summed over a run, not the length of each prompt.
- An unknown Anthropic ID is charged 4.00 / 20.00, not below any price listed here. Models absent from this table that
  cost more than that are undercharged.
- Cache reads and writes are not priced separately (unchanged).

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

## Non-functional
No model or API call, and no key, is needed to test this.

## Open questions
None.
