# Independent review of PR #167 · issue #156

Reviewed 6068236898b767f0c95e088cd6b43ffce37061c4 on 2026-12-19 UTC. Merge base 62e867a30897c1c010c7bd6bfb256caccfd27bff. Go 1.27.5 darwin/arm64, Python 3.9.6 (agents 3.14.8), Docker 29.10.2.

## Local evidence

| Command | Exit | Passed | Failed | Skipped | Duration |
|---|---:|---|---:|---:|---:|
| make lint | 0 | go vet clean | 0 | 0 | 1s |
| make test | 0 | 20 Go packages, 133 Python | 0 | 28 Go cases in JSON run | 40s |
| make test-e2e | 0 | 1 | 0 | 0 | 17s |
| make test-pg | 0 | 68 including subtests | 0 | 0 | 3s |

The separate Go JSON run recorded 490 passes including subtests. The dedicated isolated Postgres run covered the database skips. TestStartRefusesBusyConsolePort skipped because port 18088 was occupied, including on individual retries. Logs retain the final 300 lines and any failures, skips or panics. No self-target work order ran.

Claude Code used only local Ollama at 127.0.0.1:11434 with no hosted fallback. All four reported passing.

| Target | Exit | modelUsage | Input / output tokens | Permission denials |
|---|---:|---|---:|---:|
| lint | 0 | qwen3.8:27b | 722 / 353 | 0 |
| test | 0 | qwen3.8:27b | 1082 / 208 | 0 |
| test-e2e | 0 | qwen3.8:27b | 653 / 194 | 0 |
| test-pg | 0 | qwen3.8:27b | 2851 / 529 | 0 |

## Scenario coverage

| Scenario | Given, when, then | Tests in internal/api/review_kill_test.go | Result |
|---|---|---|---|
| S112-3 | With independent flags, GET /v1/system separates self-hosting from sorted class results | TestReviewKillState L46, TestReviewKillStateKeepsClassRows L82 | Pass |
| S156-1 | With default or overridden repo, GET mirrors its flag and keeps class results | TestReviewKillState L46, TestReviewKillStateKeepsClassRows L82 | Pass |
| S156-2 | With missing, unsupported or failing checker, GET reports killed and safe text | TestReviewKillState L46 | Pass |

An additional temporary Go overlay confirmed global kill on with self-hosting off keeps every class killed.

## Review gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Link | Pass | main, #156, P09, ADR-0025, self-hosting, matching project spec docs/specs/156-review-kill.md |
| 2 CI | Pass | All six checks linked below |
| 3 Scope | Pass | Only extra commit cc6b4d1 adds the parent spec for #112 |
| 4 Invariants | Pass | Same FACTORY_SELF_REPO for checker and API. Errors force killed even on false returns. No workflow or replay, budget, contract, forbidden path, AWS or policy changes |
| 5 Decisions | Pass | Existing TargetChecker and ADR-0025 apply |
| 6 Local | Pass | All four targets exited zero with skips disclosed above |
| 7 Spec | Pass | Both child scenarios and parent S112-3 traced above |
| 8 Hygiene | Pass | P09 commits, clean diff check, no credentials or binaries |

## CI on reviewed head

- [agents](https://github.com/tmorais/software-factory/actions/runs/50524807020/job/155897925746) pass
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50524807020/job/155897925677) pass
- [egress](https://github.com/tmorais/software-factory/actions/runs/50524807020/job/155897925388) pass
- [go](https://github.com/tmorais/software-factory/actions/runs/50524807020/job/155897925665) pass
- [images](https://github.com/tmorais/software-factory/actions/runs/50524807020/job/155897925690) pass
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50527048298/job/155904925270) pass
