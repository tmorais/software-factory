# PR #149 review for #64, round two

Reviewed a1b9b8838c40896eb927a7b03a66a58261ef1421 against merge base f98d3f493c99bbe09253ec45721cc46d9e4925c4 on 2026-12-19 UTC. Go 1.27.5 darwin/arm64, system Python 3.9.6, pytest Python 3.14.8, Docker 29.10.2.

## Decision

The mixed-worker finding at 6cd3240 is resolved. Under the trusted factoryd namespace assumption, only workers with all seven real modes register on factory-playbooks-self-hosting-v1. TemporalRunner selects that queue for self orders. The Go SDK v1.50.0 ActivityOptions default inherits the workflow queue, and no playbook activity changes it. Fake peers poll only the ordinary queue.

Readiness uses a five-second lookup deadline and accepts each poller age in [0, 75s). The API rejects missing, stale or future evidence before storage. A worker that stopped recently may still appear ready. An accepted order then waits for an eligible worker and cannot fall back to fake peers. The tests model queue membership and fresh versus stale evidence. They do not measure the exact expiry boundary or run live self-targets. No cutover or model inference tests were attempted.

## Scenario trace

TestCreateAdapterAdmission is in internal/api/api_test.go. TestWorkerAdmission is in internal/api/worker_admission_test.go. Line references identify scenario tags.

| Scenario | Test | Observed result | Status |
|---|---|---|---|
| S64-1 / S49-12 | TestCreateAdapterAdmission L121 | Wrong or absent modes return 409 with required settings and no storage or start | Pass |
| S64-2 | TestCreateAdapterAdmission L131 | Real modes and ready runner return 202 with one start | Pass |
| S64-3 | TestCreateAdapterAdmission L133 and TestWorkerAdmission L83 | Sandbox starts on ordinary queue without readiness probes | Pass |
| S64-4 | TestWorkerAdmission L71 | No worker, fake only, missing task type, stale pollers and lookup errors return 409 before storage or start | Pass |
| S64-5 | TestWorkerAdmission L78 | Combined, split and mixed configurations start on dedicated queue excluding fake peers | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, closes #64, project 2 P08 ADR-0014 self-hosting, matching docs/specs/64-self-target-adapters.md |
| 2 CI | Pass | Six checks linked below |
| 3 Scope | Pass | API admission, worker routing, spec and tests cover #64 |
| 4 Invariants | Pass | Workflow order, charter, kill checks and budget unchanged. Existing assertions preserved |
| 5 Decisions | Pass | Existing Temporal stack, ADR-0025 cutover remains pending, decision log regeneration clean |
| 6 Local suites | Pass | Independent results below |
| 7 Spec | Pass | All five scenarios traced above |
| 8 Hygiene | Pass | P08 commits, clean diff check, no secrets or binaries |

## Local verification

Claude Code invoked a fixed script using only local Ollama qwen3.8:27b with one denied attempt to read the script via cat. Execution was allowed and all four exits were independently verified. An earlier invocation had two path allowlist denials before any suite ran. Suites were model-free. Logs fit within 300 lines each. Standard Go summaries show package counts and omit individual skip counts.

| Command | Exit | Seconds | Passed | Failures or skips reported |
|---|---|---|---|---|
| make lint | 0 | 3 | clean | 0 |
| make test | 0 | 21 | 20 Go packages, 133 Python tests | 0 |
| make test-e2e | 0 | 13 | 1 Go package | 0 |
| make test-pg with isolated Postgres 17 via reviewer-pg.sh | 0 | 5 | 3 Go packages | 0 |

## GitHub checks

- [work-item](https://github.com/tmorais/software-factory/actions/runs/50441434615/job/155638398803)
- [agents](https://github.com/tmorais/software-factory/actions/runs/50441430932/job/155638387534)
- [go](https://github.com/tmorais/software-factory/actions/runs/50441430932/job/155638387605)
- [images](https://github.com/tmorais/software-factory/actions/runs/50441430932/job/155638387656)
- [egress](https://github.com/tmorais/software-factory/actions/runs/50441430932/job/155638387272)
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50441430932/job/155638387531)
