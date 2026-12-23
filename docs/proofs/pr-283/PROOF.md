# Proof of work: PR #283 (closes #272)

- PR: https://github.com/tmorais/software-factory/pull/283
- Reviewed SHA: 5f775d0ddf1b5d61253a7effc552a5524653c6f7
- Merge base: a0a029b040c1bcf46084e97ef85faa64d07e639a
- Date: 2026-12-23T13:57Z
- go1.27.5 darwin/arm64, Python 3.15.3 (system; agents venv built by `make setup-agents`), Docker 29.10.2
- Route (ADR-0025): ordinary PR. The local factory lists 17 Work Orders, all for tmorais/factory-sandbox.

## Commands
Logs are trimmed to the last 300 lines (none was longer). The suites ran in parallel.

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | venv ready | 8s |
| make lint | 0 | go vet, no findings | 2s |
| make test | 0 | Go packages ok; Python 288 passed | 44s |
| make test-e2e | 0 | ok | 14s |
| make test-pg (rv-pg-283, port 55283) | 0 | 112 PASS lines, 0 FAIL, 0 SKIP | 4s |
| reviewer-pg.sh start / stop 283 | 0 / 0 | own container, removed | 1s |
| go test -count=1 -json ./... (counts) | 0 | 912 pass, 0 fail, 42 skip | not timed |
| go test -count=1 -json ./... in test/e2e (counts) | 0 | 7 pass, 0 fail, 0 skip | not timed |
| pytest -rs --junitxml in agents (counts) | 0 | 288 pass, 0 fail, 0 skip | 18s |

The 42 Go skips are the Postgres cases run without a DSN (pgaudit, pgstore, lander). Each of the 42 test names passed in the `make test-pg` run.

Not run: no live model or API call and no inference test (the spec needs none).

## Spec trace (docs/specs/271-claude-5-6-prices.md)
Tests are in agents/tests/test_models.py; all passed in this run.

| Scenario | Given / When / Then | Test (line) | Result |
|---|---|---|---|
| S271-1 | 5.6 model / priced / list price | test_5_6_models_have_list_prices (73) | pass |
| S271-2 | unknown Anthropic ID / priced / not below any listed price, long-prompt tier included | test_unknown_anthropic_fallback_is_not_below_any_listed_price (80) | pass |
| S271-3 | Haiku, 100,000 prompt tokens / charged, finished or failed / 0.10 and 0.50 | test_haiku_long_prompt_step (108) | pass |
| S271-4 | Haiku, 100,001 / charged, finished or failed / 0.50 and 2.50 | test_haiku_long_prompt_step (108) | pass |
| S271-5 | cache reads or writes cross the step / charged / higher rate; lower at exactly 100,000 | test_haiku_step_counts_cached_prompt_tokens (117) | pass |
| S271-6 | Opus or Sonnet, 1,000,000 prompt tokens / charged / one list price | test_models_without_a_step_ignore_prompt_length (128) | pass |
| S222-3 (line edited) | hosted providers / price read / listed base prices | test_price_table (64) | pass |

## CI on the reviewed SHA
All pass, run https://github.com/tmorais/software-factory/actions/runs/51348016351: go, agents, agent-image, compose-demo, egress, images. work-item: https://github.com/tmorais/software-factory/actions/runs/51348016370

## Gates
1. Base and link: PASS. Base main; closes only #272; project item has Pillar P12, ADR-0014, Step model-prices; Spec field matches the body.
2. CI: PASS. All checks above green.
3. Scope: PASS. Price step in budget.py and models.py, its tests, specs 222 and 271.
4. Invariants: PASS. The charge for given input and output tokens is never lower than on main; the handler still charges finished and failed runs. The fallback-price test is stricter. No contract, charter, workflow, policy or credential change.
5. Decisions: PASS. No new technology; decision log untouched.
6. Suites: PASS. Table above.
7. Spec: PASS. Trace above. The diff adds no behaviour the spec omits.
8. Hygiene: PASS. No secrets or binaries; both commits cite P12 and ADR-0014.
9. Security (ADR-0027): PASS. Dispatch ctx_e7b58a0d14ab, succeeded, claude-sonnet-5-6, verdict pass on the reviewed SHA; findings critical 0, high 0, medium 0, low 0. Its transcript loads the definition from origin/main first and reads the whole diff. Fresh terminal. Its workspace HEAD and reflog do not contain the reviewed SHA. Clean checkout: not verifiable. An earlier pass (ctx_9dee446f0c99, a23682a3) does not cover this head and was not relied on; no block verdict was found on any head.

## Notes
- A Haiku run whose total prompt tokens pass 100,000 is charged entirely at the long-prompt rate. This is deliberate, documented in spec 271 and can overstate cost by up to 5x.
- Rates and the counting of cache reads and writes were checked against the public pricing page on 2026-12-23.
- Cached tokens count toward the step but are not charged (unchanged, documented). The agents configure no prompt caching.
