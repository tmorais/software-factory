# Hybrid routing review · PR #88 · issue #87
Reviewed 4ead2490382c9a48ebba4464e9e6364ab4a74648 on 2026-12-17 UTC. Merge base 32379281d33e62774853097f61fd256f148f034d.
Go 1.27.5, Python 3.9.6 (system), Docker 29.8.1.
Agent virtualenv Python 3.14.8.

| Command | Exit | Passed | Failed | Skipped | Seconds |
|---|---:|---:|---:|---:|---:|
| make lint | 0 | 1 | 0 | 0 | <1 |
| make test | 0 | 349 Go including PG and subtests, 104 Python | 0 | 0 outstanding | 18 |
| make test-e2e | 0 | 1 | 0 | 0 | 8 |
| make test-pg | 0 | 68 including subtests | 0 | 0 | 2 |

The first instrumented unit attempt exited 2 because global GOFLAGS=-json conflicted with the architecture test's go list -f. Re-ran make test unmodified. Collected Go counts via a separate go test -count=1 -json ./... with throwaway Postgres to include all database tests. Logs trimmed to final 300 lines plus FAIL, SKIP or panic.

| Scenario | Given, when, then | Tests | Result |
|---|---|---|---|
| S87-1 | Hybrid initial and repair attempts plan, edit, verify and review before publishing the approved tree | TestHybrid/success internal/agenthttp/hybrid_test.go:19 | Pass |
| S87-2 | Invalid replies, rejection, CI failure, kill or insufficient funds stop publication and account for known and unknown costs | TestHybrid internal/agenthttp/hybrid_test.go:19 and TestHybridPartialSpend internal/playbook/failed_attempt_test.go:48 | Pass |
| S87-3 | Frontier roles are tool-free and writer lacks shell and refuses cloud selection | test_frontier and test_writer agents/tests/test_hybrid.py:17,46 | Pass |
| S87-4 | Explicit http and fake modes retain their adapters | TestAgentModes cmd/factoryd/hybrid_test.go:13 | Pass |

| Gate | Result | Evidence |
|---|---|---|
| 1 | Pass | Main, #87, project P03, ADR-0010, Hybrid routing, matching spec path. |
| 2 | Pass | Six green checks including compose-demo. |
| 3 | Pass | Hybrid routing, provider separation and matching docs and tests. |
| 4 | Pass | Kill checks at stages, spend propagated on retries, verified tree pinned, unchanged workflow activity order. |
| 5 | Pass | ADR-0026 has door and fitness function. Decision log rebuilt without drift. |
| 6 | Pass | Local suite above, simulated model endpoints. |
| 7 | Pass | Four scenarios traced above. |
| 8 | Pass | P03 and P08 commit references. No secrets or generated binaries in the patch. |

## CI checks
- [go](https://github.com/tmorais/software-factory/actions/runs/50052904972/job/154303655025) SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50052905009/job/154303654059) SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50052904972/job/154303654353) SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50052904972/job/154303653913) SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50052904972/job/154303654474) SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50052904972/job/154303654502) SUCCESS

The owner [approved ADR-0026](https://github.com/tmorais/software-factory/pull/88#issuecomment-7806294507), then [confirmed on #87](https://github.com/tmorais/software-factory/issues/87#issuecomment-7806828808) in response to the [CI workflow question](https://github.com/tmorais/software-factory/pull/88#issuecomment-7806532810).
