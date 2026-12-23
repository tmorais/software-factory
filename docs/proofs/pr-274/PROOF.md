# Proof of work: PR #274, issue #271 (list prices for the Claude 5.6 models)

| Field | Value |
|---|---|
| Reviewed SHA | `67a3febdc9733e4dc917a2a2f1d903262645756a` |
| Merge base | `e2471fe75b6755a7aff02c36baba0189bdf6c6d7` (main; branch 0 behind) |
| Date (UTC) | 2026-12-23 |
| Toolchain | go1.27.5 darwin/arm64; system Python 3.15.3; agents venv Python 3.14.11; Docker 29.10.2 |
| Reviewer | Claude (claude-sonnet-5-6), Orca worker, did not author the PR |
| Route (ADR-0025) | Ordinary. All 12 local Work Orders target `tmorais/factory-sandbox`; none match this repo, PR, branch or head (read-only query) |
| P13 memory | Brief `patterns.md` (reviewed main f1b7e4a) was outdated (freshness exit 1), so `docs/diary/lessons.md`: dedicated review DB port, check DB skips run in `test-pg`, separate Go JSON counts |

## Commands (run by the reviewer at the reviewed SHA)
| Command | Exit | Counts | Seconds |
|---|---|---|---|
| `make setup-agents` | 0 | n/a | n/a |
| `make lint` (gofmt, go vet) | 0 | no findings | 2 |
| `make test` | 0 | Go packages ok; 259 Python tests passed | 44 |
| `make test-e2e` | 0 | package ok | 14 |
| `make test-pg` (rv-pg-274, port 55274) | 0 | 112 pass lines, 0 skip, 0 fail | 3 |
| `go test -count=1 -json ./...` (counts) | 0 | 912 pass, 0 fail, 42 skip | n/a |
| `go test -count=1 -json ./...` in `test/e2e` (counts) | 0 | 7 pass, 0 fail, 0 skip | n/a |
| `pytest -q -rs --junitxml` in `agents` | 0 | 259 passed, 0 skipped | n/a |

The 42 Go skips all need `FACTORY_TEST_PG_DSN` (pgstore 30, pgaudit 11, lander 1). Each of those names passed in `test-pg`.
The first `test-pg` attempt did not start: the reviewer's shell rejected an unquoted `?` in the DSN. It was rerun quoted.
`lint`, `test` and `test-e2e` ran in parallel; `test-pg` ran after them.
Logs here are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

Not run: no inference test, model call or API call (none is needed for this change).

## Prices (checked by the reviewer)
Source: https://platform.claude.com/docs/en/about-claude/pricing and
https://platform.claude.com/docs/en/models/overview, fetched 2026-12-23. USD per million input / output tokens.

| Model ID | Page | Code |
|---|---|---|
| `claude-opus-5-6` | 4 / 20 | 4 / 20 |
| `claude-sonnet-5-6` | 2 / 10 | 2 / 10 |
| `claude-opus-5-5` | 4 / 20 | 4 / 20 |
| `claude-sonnet-5-5` | 2 / 10 | 2 / 10 |
| `claude-haiku-5-5`, prompts up to 100K | 0.10 / 0.50 | 0.10 / 0.50 |

- Both 5.6 IDs appear on the models overview page.
- The pricing page says Claude 4.6 and later models, except Haiku 5.5, bill the full 1M context at standard pricing.
- Haiku 5.5 over 100K is 0.50 / 2.50 and is not modelled: known gap, #272.
- The Bedrock entry (3 / 15) is not tied to a model and was not verified against this page.

**Budget:** not a loosening, so no escalation. Only the charge for Sonnet 5.6 drops (4 / 20 fallback to its list price
2 / 10); Opus 5.6 is 4 / 20 before and after. The same `max_usd` therefore covers about twice the Sonnet 5.6 tokens,
which matches what is billed. No budget, cap, default, fallback or enforcement code changes.

## Spec trace (docs/specs/271-claude-5-6-prices.md)
| Scenario | Given / When / Then | Test | File:line | Result |
|---|---|---|---|---|
| S271-1 | `anthropic` provider / read the price of either 5.6 model / its own entry, 4/20 or 2/10 | `test_5_6_models_have_list_prices` (2 cases) | `agents/tests/test_models.py:72` | pass |
| S271-2 | listed Anthropic prices / compare with fallback / fallback input and output not below the highest listed | `test_unknown_anthropic_fallback_is_not_below_any_listed_price` | `agents/tests/test_models.py:79` | pass |

Mutation check in a scratch copy: with the two 5.6 entries removed, both S271-1 cases failed and S271-2 still passed.

## CI on the reviewed SHA (all success)
- [agents](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570022002)
- [egress](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570021938)
- [agent-image](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570021903)
- [images](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570021884)
- [go](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570021820)
- [work-item](https://github.com/tmorais/software-factory/actions/runs/51328682363/job/158570021808)
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/51328682328/job/158570021375)

## Security review (separate, independent)
Pass at the reviewed SHA, no introduced findings:
https://github.com/tmorais/software-factory/pull/274#issuecomment-7992342264

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #271; project item has P12, ADR-0014, step `model-prices`, Spec field equal to the PR's `Spec:` line |
| 2 CI | pass | seven checks success on the reviewed SHA |
| 3 Scope | pass | four files: two price rows, their tests, one comment line in `.env.example`, the spec |
| 4 Invariants | pass | no contract, charter, kill-switch, workflow or credential change; no test weakened; budget enforcement unchanged |
| 5 Decision hygiene | pass | no new technology or reversed decision; no decision-log change |
| 6 Suite | pass | lint, unit, e2e and Postgres all exit 0 (table above) |
| 7 Spec match | pass | S271-1 and S271-2 tested; the spec is linked through the project Spec field (the issue body has no link, as with #222 and #243) |
| 8 Hygiene | pass | no secrets or binaries in the diff; both commits cite P12 and ADR-0014 |

## Follow-up (not part of this PR)
The unknown-model fallback (4 / 20) is below some list prices on the same page, for example Fable 5.2 (8 / 40), so an
unlisted model of that price would be undercharged. It predates this PR. The code comment calls the fallback "the most
expensive listed model", meaning the models in this table.
