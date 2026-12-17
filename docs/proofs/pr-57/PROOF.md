# PR #57 · Console agent runs

Issue #42 · ADR-0015, ADR-0019, ADR-0020 · Thu Dec 17 16:30:27 UTC 2026

Reviewed `fa8e700da56ea7991afa5d558fb56f2d8d0d550b` on merge base `dcaa37e6c6949a846ab0f54b758cc186efe79da8`.
go version go1.27.5 darwin/arm64 · Python 3.9.6 · Docker version 29.10.2, build 57d3ebd · Tests: Python 3.14.8

## Verification

All local checks passed. Go counts include an additional JSON run against the same disposable PostgreSQL. Each committed log keeps its last 300 lines and all FAIL, SKIP or panic lines, with local details sanitized.

| Command | Exit | Passed | Failed | Skipped | Seconds |
|---|---:|---|---:|---:|---:|
| `make lint` | 0 | format and vet | 0 | 0 | 1 |
| `make test` | 0 | 368 Go including subtests, 104 Python | 0 | 0 | 18 |
| `make test-e2e` | 0 | 1 Temporal package | 0 | 0 | 8 |
| `make test-pg` | 0 | 68 tests and subtests | 0 | 0 | 1 |
| `go test -race -count=1 ./internal/api` | 0 | 1 API package | 0 | 0 | 5 |

## Scenario trace

The independent probe against Jaeger 2.23.0 returned HTTP 200 for the tagged synthetic trace and a structured 404 for an unrelated ID.

| Scenario | Given / When / Then | Test | Location | Result |
|---|---|---|---|---|
| S42-1 | With spans and audit events, GET returns ordered invocations and cost | `TestAgentRunsReturnsInvocationsFromSpans` | internal/api/agentruns_test.go:139 | PASS |
| S42-1 | With spans and audit events, GET returns ordered invocations and cost | `TestAgentRunsFallsBackToChatSpansForModelAndTokens` | internal/api/agentruns_test.go:174 | PASS |
| S42-2 | With planted content, GET omits sensitive text and masks unsafe names | `TestAgentRunsNeverReturnsContent` | internal/api/agentruns_test.go:194 | PASS |
| S42-3 | When Jaeger fails, GET degrades with audit data intact | `TestAgentRunsDegradesWithAReason` | internal/api/agentruns_test.go:207 | PASS |
| S42-4 | For unknown IDs, GET returns 404 without querying Jaeger | `TestAgentRunsUnknownWorkOrderIs404` | internal/api/agentruns_test.go:261 | PASS |
| S42-5 | With large or slow queries, GET enforces bounds and timeout | `TestAgentRunsLookupIsBounded` | internal/api/agentruns_test.go:268 | PASS |
| S42-6 | With a separate UI base, links use it and exclude invalid IDs | `TestAgentRunsDeepLinksUseTheBrowserFacingURL` | internal/api/agentruns_test.go:348 | PASS |
| S42-7 | Under Compose, factoryd reaches Jaeger directly over internal obs | `TestComposeKeepsJaegerQueryOnAnInternalNetwork` | internal/api/agentruns_test.go:378 | PASS |

## CI on reviewed head

- [agents](https://github.com/tmorais/software-factory/actions/runs/50101710369/job/154474791762) passed
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50101710695/job/154474793078) passed
- [go](https://github.com/tmorais/software-factory/actions/runs/50101710369/job/154474791561) passed
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50101710369/job/154474791871) passed
- [images](https://github.com/tmorais/software-factory/actions/runs/50101710369/job/154474791385) passed
- [egress](https://github.com/tmorais/software-factory/actions/runs/50101710369/job/154474791357) passed

## Merge gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Link | PASS | main, #42, P10, ADR-0015, local-14, docs/specs/42-agent-runs.md. Prior proof commits are reviewer work. |
| 2 CI | PASS | Six checks including compose-demo passed on the reviewed head. |
| 3 Scope | PASS | Agent read API, Jaeger links, internal wiring, tests and documentation. |
| 4 Invariants | PASS | Bounded read-only request, field allow-list, no workflow or policy change. |
| 5 Decisions | PASS | Existing Jaeger and stdlib client. Generated decision log unchanged. |
| 6 Verification | PASS | Local suite, isolated Postgres on 55057, API race detector. |
| 7 Spec | PASS | S42-1 through S42-7 exercised by eight passing tests. |
| 8 Hygiene | PASS | ADR-linked work, no generated binaries or credentials. |

The owner approved the third-round escalation and internal Compose wiring directly under the review question.
