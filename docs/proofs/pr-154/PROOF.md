# Review of PR #154 for issue #110

Reviewed 5aa137d05bc341adab0229027ef00491787549f4 against main 62e867a on 2026-12-19 UTC. Independent reviewer OpenAI Codex, P13, ADR-0021, ADR-0024 and ADR-0025.

[Spec](../../specs/110-factory-pr.md) matches the issue, PR and project. GitHub reports #110 as the only closing issue of this implementation PR.

## Scenario trace

| Scenario | Reviewer test in internal/agenthttp | Observation |
| --- | --- | --- |
| S110-1 | TestFactoryLink (runner_test.go:381, PASS) | The approved feature fixture compiles with its label and validated intent pointer. The fake forge captures the exact body below despite an injected second directive in the agent summary. Auto-Fix advances the same branch without another forge call. |
| S110-2 | TestInvalidFactoryLink (runner_test.go:433, PASS) | Both entry points reject absent, duplicate, foreign, mismatched, traversal, newline and leading-zero inputs as non-retryable InvalidSource before workspace creation. |
| S110-3 | TestSandboxBody (runner_test.go:462, PASS) | The sandbox keeps its original summary without automatic linkage. |

The fixture uses a synthetic spec path. The ID is restricted to path-safe characters before interpolation.

```text
Closes #110
Spec: docs/specs/110-demo.md

Opened by the software factory for Work Order `wo-2026-000110`.
```

TestRetryReusesOpenPR covers retry on the sandbox. The shared EnsurePR looks up the open head before creation and returns its number without changing the body. Existing PR repair is outside scope.

## Qualification boundary

The offline check counted one closing directive and one matching Spec line in the exact fixture expectation. The work-item shell block ran with stubbed GraphQL responses. It accepted local #110 and rejected a foreign-only result. The workflow checks existence of a local closing issue. It does not enforce uniqueness or the Spec line. GitHub work-item on #154 covers the implementation PR only. Live generated PR parsing, checks and post-fix linkage remain unqualified. No live factory run or cutover occurred.

## Local execution

Go 1.27.5, Python 3.14.8, Docker 29.10.2, darwin/arm64. Claude Code launched a fixed script through loopback Ollama. The deterministic suites used no inference. Postgres ran in an isolated reviewer container on port 55154.

| Command | Exit | Passed / failed / skipped | Seconds |
| --- | --- | --- | --- |
| make lint | 0 | 1 check / 0 / 0 | 3 |
| make test | 0 | 133 Python tests plus Go packages / 0 / see JSON | 39 |
| make test-e2e | 0 | 1 package / 0 / 0 | 10 |
| make test-pg | 0 | 68 including subtests / 0 / 0 | 2 |
| go test -json ./... | 0 | 493 including subtests / 0 / 28 | 22 |
| pytest -q with JUnit output | 0 | 133 / 0 / 0 | 13.76 |

The 27 database skips all passed by name in make test-pg. The running console occupied 18088 on the host. See the separate isolated run below. Committed logs retain up to 300 final lines each plus any failure, panic and skip lines.

## CI on 5aa137d

- [agents](https://github.com/tmorais/software-factory/actions/runs/50494660133/job/155804685513) pass
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50494660133/job/155804685347) pass
- [egress](https://github.com/tmorais/software-factory/actions/runs/50494660133/job/155804685357) pass
- [go](https://github.com/tmorais/software-factory/actions/runs/50494660133/job/155804685363) pass
- [images](https://github.com/tmorais/software-factory/actions/runs/50494660133/job/155804685226) pass
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50494660109/job/155804685050) pass

## Gates

| Gate | Result | Evidence |
| --- | --- | --- |
| 1 Link | PASS | main, #110 only, P13, ADR-0025, project Step and matching Spec |
| 2 CI | PASS | All six linked jobs green |
| 3 Scope | PASS | Runner, tests and spec only |
| 4 Invariants | PASS | Validation precedes side effects. No policy, budget, kill switch, schema or workflow changes |
| 5 Decisions | PASS | Existing compiler contract and ADRs retained. Decision log regenerated cleanly |
| 6 Local | PASS | Mandatory commands and isolated coverage above and below |
| 7 Spec | PASS | All three scenarios asserted |
| 8 Hygiene | PASS | P13 and ADR-0025 cited, no secrets or binaries |

TestStartRefusesBusyConsolePort passed in an isolated Linux arm64 container with networking disabled. The unmodified scripts test binary ran with -test.run ^TestStartRefusesBusyConsolePort$ and returned 0 in 4 seconds including compilation. All skipped cases are accounted for.

Both Claude Code reports list only qwen3.8:27b and zero permission denials. Exit codes and logs were checked independently. No hosted fallback or unavailable prerequisites.
