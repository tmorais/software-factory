# Proof of work: PR #244 (closes #222)

- PR: https://github.com/tmorais/software-factory/pull/244
- Issue: https://github.com/tmorais/software-factory/issues/222
- Reviewed SHA: e9190da05f2cf1569cabca20c7e5720c3e856d4c (author head 6fceca1b7759624c29989b955fc9c32e5fb4c348 plus a merge of main; the PR's own diff is identical before and after)
- Merge base: 8ca880d31c43776c6a4f309a6d4a7cdac05a6905
- Date: 2026-12-22 (UTC)
- Tools: go 1.27.5 darwin/arm64; python 3.14.11 (agents venv), 3.15.3 (system); Docker 29.10.2
- Route: ordinary PR. No Work Order for this repo (all 4 orders in the local factory target tmorais/factory-sandbox), branch tmorais/local-token-price-222, closes only #222.
- P13 memory: docs/diary/lessons.md (nightly brief stale). Lessons applied: separate JSON counts; database skips checked against make test-pg; dedicated database port.
- Caveman: caveman_stats called; tool output was compacted by the proxy.
- Logs here hold every FAIL/SKIP/panic line followed by the last 300 lines.

## Commands (run by the reviewer at the reviewed SHA, the five suites in parallel)

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | venv built | |
| make lint | 0 | clean | 1s |
| make test | 0 | Go packages ok, 240 Python passed | 37s |
| make test-e2e | 0 | ok | 10s |
| make test-pg (rv-pg-244, port 55244, then stopped) | 0 | 112 pass, 0 fail, 0 skip | 3s |
| make test-console | 0 | 89 pass, 0 fail, 0 skip | 2s |
| go test -count=1 -json ./... | 0 | 896 pass, 0 fail, 42 skip (all 42 pass in test-pg) | |
| pytest --junitxml | 0 | 240 tests, 0 failures, 0 errors, 0 skipped | |
| go test -count=1 -json ./... in test/e2e | 0 | 4 pass | |

Not run: no local or hosted model (tests are model-free; loading one was out of scope). So it is not verified that charged token counts equal the Ollama log figures in the spec.

## Spec trace (docs/specs/222-nominal-local-token-price.md)

| Scenario | Given / When / Then | Tests | Result |
|---|---|---|---|
| S222-1 | ollama / 8415 in, 895 out / completed, cost 0.0258 | agents/tests/test_failed_attempt_cost.py:86; test_models.py:56 | pass |
| S222-2 | cap 0.01 / step spends more / budget-exceeded; halted after one attempt, no push, PR or land | test_failed_attempt_cost.py:91; internal/agenthttp/local_price_test.go:19 | pass |
| S222-3 | anthropic, bedrock / price read / unchanged | agents/tests/test_models.py:56 | pass |
| S222-4 | local run / PR body or Console / labelled nominal; hosted PR body unchanged | local_price_test.go:56; console/test/views.test.mjs:74; overview.test.mjs:111 | pass |
| S222-5 | hybrid near cap / verification passes / no review, no push, both costs | internal/agenthttp/hybrid_test.go:49 | pass |

## Focused checks

- Price tables: the only change against main in kit/models.py is the ollama row (0/0 to 2/10) and its comment. Hosted rows are byte-identical.
- Weakened tests: test_local_models_are_free_but_priced asserted the 0 price this change removes. test_price_table replaces it and pins input and output for both hosted providers and each listed Anthropic model. All other test edits only add.
- Known and unknown spend: the workflow charges 25% of the cap only when no cost is reported, which depends on presence, not value. A known local failure now charges more than before (was 0). Nothing is loosened.
- Cut-off attempts: a probe with a fake Strands model stopping at max_tokens (4096 in, 1000 out) raised MaxTokensReachedException with usage recorded, and partial_cost returned 0.018192. As for hosted runs, a model call that dies before reporting usage adds nothing to a known cost.
- Rounding: cost is rounded to 4 decimals on completed runs outside hybrid and on every failed run (kit/http_runtime.py:112), so only charges under 0.00005 USD vanish. Audit cost_usd has 2 decimals (disclosed in the spec).
- Over a 0.01 cap: one invocation over the cap ends budget-exceeded before commit, push and PR. A failed attempt over the cap halts without retry. Hybrid checks the remaining budget before push.
- Cumulative breach (follow-up, not introduced here): a failed attempt at 0.008 then a successful retry at 0.008, cap 0.01, pushed the branch and opened a PR, then ended halted and did not land. The single-provider agent compares each invocation with the full max_usd, and the workflow checks after the activity has pushed. workflow.go and the push path are unchanged by this PR, and hosted runs behave this way on main. Invariant 4 and spec 49 section 6 (halt before land) hold.
- Missing "nominal" label on the halt reason and audit cost_usd: neither the issue nor the spec requires it; the spec names it as a limit. Follow-up.
- Budget change approval: issue comments 7951960071 (option A) and 7961865574 (monthly cap, Sonnet rate for local tokens). The monthly cap is #242, out of scope.

## CI on the reviewed SHA (all pass)

agents, compose-demo, egress, go, images: https://github.com/tmorais/software-factory/actions/runs/51136175697
work-item: https://github.com/tmorais/software-factory/actions/runs/51136175746

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #222; project Pillar P12, ADR-0025, Step self-hosting, Spec field equals the PR's Spec line; no prior docs/proofs change |
| 2 CI | pass | all six checks green on e9190da |
| 3 Scope | pass | price row, nominal labels, spec, two doc lines, tests |
| 4 Invariants | pass | budget enforcement not loosened; workflow, charter, kill switch, policies untouched |
| 5 Decision hygiene | pass | no new technology or reversed decision; decision log untouched |
| 6 Suite | pass | table above, all exit 0 |
| 7 Spec match | pass | S222-1 to S222-5 covered and passing |
| 8 Hygiene | pass | no secrets or binaries; author commits cite P12 ADR-0025 (the update-branch merge commit is squashed away) |
