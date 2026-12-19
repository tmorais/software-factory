# PR #149 review for #64

Reviewed 6cd324010e052b87ba6edde949081ad68ea304aa against merge base f98d3f493c99bbe09253ec45721cc46d9e4925c4 on 2026-12-19 UTC. Go 1.27.5 darwin/arm64, system Python 3.9.6, pytest Python 3.14.8, Docker 29.10.2.

## Decision

**High — the API can start a self-targeted workflow on fake adapters.** At internal/api/api.go:150 the guard trusts the API process flags. Start an API with all seven required flags and -worker=false. Start a separate -api=false worker in the same Temporal namespace with the same Postgres store but fake CI, risk or agent. The API passes the local check, stores the order and starts the workflow on playbook.TaskQueue (internal/api/temporal.go:24). That worker polls the same queue and registers its own ports (cmd/factoryd/main.go:169–181). Adding a real worker alongside it still allows fake activities. This violates the required 409 before storage or workflow start. The PR description acknowledges this limitation, but #64 and S49-12 give no mixed-deployment exception.

Ensure only eligible workers can receive self-hosted workflow and activity tasks and refuse admission when the executing configuration cannot be established. Add deterministic split and mixed-worker cases with shared storage, including a negative assertion of no persistence or workflow start when only a fake worker is available. Preserve unrelated targets. No live self-target run is needed.

This is a static finding. The new spec excludes worker discovery, but the parent scenario still requires refusal. No cutover, live self-target or inference test was attempted.

## Scenario trace

All rows use TestCreateAdapterAdmission in internal/api/api_test.go with an in-memory store and fake runner.

| Scenario | Given and when | Expected and observed | Line | Result |
|---|---|---|---|---|
| S64-1 | Create self order with wrong or unset API modes | 409 names required settings, no record or start | 119 | Pass |
| S64-2 | Create self order with seven real API modes | 202 and one start | 129 | Pass |
| S64-3 | Create sandbox order with defaults | 202 and one start | 131 | Pass |
| S49-12 | Real API flags, fake worker on shared queue | Expected refusal, code admits order | internal/api/api.go:150 | Fail by inspection |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, closes #64, project 2 P08 ADR-0014 self-hosting, matching docs/specs/64-self-target-adapters.md |
| 2 CI | Pass | Six checks linked below |
| 3 Scope | Fail | Only relevant files changed, but #64 remains incomplete for split processes |
| 4 Invariants | Pass | No changes to charter, kill checks, budget, workflow or existing assertions |
| 5 Decisions | Pass | No new stack, decision log regeneration clean. No owner waiver for mixed workers |
| 6 Local suites | Pass | See command results |
| 7 Spec | Fail | S64 passes locally but narrows S49-12 |
| 8 Hygiene | Pass | P08 commit, clean diff check, no secrets or binaries |

## Local verification

Claude Code used only local Ollama qwen3.8:27b to invoke a fixed script. The suites were model-free. Counts use Go packages and Python tests as reported by make. Logs fit within 300 lines each. No individual Go skip counts are available from standard make output.

| Command | Exit | Seconds | Passed | Failures or skips reported |
|---|---|---|---|---|
| make lint | 0 | 1 | clean | 0 |
| make test | 0 | 36 | 20 Go packages, 133 Python tests | 0 |
| make test-e2e | 0 | 12 | 1 Go package | 0 |
| make test-pg with isolated Postgres 17 via reviewer-pg.sh | 0 | 2 | 3 Go packages | 0 |

## GitHub checks

- [work-item](https://github.com/tmorais/software-factory/actions/runs/50440006259/job/155633741534)
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50440006282/job/155633742259)
- [go](https://github.com/tmorais/software-factory/actions/runs/50440006282/job/155633742098)
- [agents](https://github.com/tmorais/software-factory/actions/runs/50440006282/job/155633742273)
- [images](https://github.com/tmorais/software-factory/actions/runs/50440006282/job/155633742262)
- [egress](https://github.com/tmorais/software-factory/actions/runs/50440006282/job/155633742301)
