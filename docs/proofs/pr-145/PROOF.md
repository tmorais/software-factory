# PR #145 · Issue #96 · 2026-12-18 UTC

Reviewed 9c58c6cb4e26a7ee701b06d148ccffbca7222ef7 against c8ba0fbe6bc89f5a7a14ff7b303bbc54599491e3.
Go 1.27.5 darwin/arm64, Python 3.9.6 (venv 3.14.8), Node 26.10.0, Docker 29.10.2.

| Command | Exit | Pass / fail / skip | Seconds |
|---|---|---|---|
| make setup-agents | 0 | ready | 8 |
| make lint | 0 | vet and formatting passed | 1 |
| make test | 0 | Go 445 / 0 / 28, Python 129 / 0 / 0 | 27 |
| make test-console | 0 | 72 / 0 / 0 | 1 |
| make test-e2e | 0 | 1 package / 0 / 0 | 7 |
| make test-pg | 0 | 68 / 0 / 0 | 2 |

Go JSON rerun includes subtests. PostgreSQL on port 55145 covered 27 database skips.
The active demo occupied 18088. TestStartRefusesBusyConsolePort passed in isolated Linux after supplying missing jq and Docker CLI prerequisites.
Logs fit within 300 lines each. No inference, Ollama or AWS required.

## [Console parity](../../specs/96-console-parity.md)

| Scenario | Given, when and expected result | Test | Result |
|---|---|---|---|
| S96-1 | Same order in both views shows budget, run and safe policy metadata | internal/api/console_test.go:278 TestConsoleParity and console/test/views.test.mjs:144 fleet budget | Pass |
| S96-2 | Local diagnostics show check time and filter destinations | TestConsoleParity and console/test/views.test.mjs:160 check time | Pass |
| S96-3 | Narrow fleet supports keyboard scrolling and disconnect shows stale state | console/test/views.test.mjs:174 keyboard users and console/test/live.test.mjs:125 disconnect | Pass |

## Independent Chrome run

Temporary loopback Go server on 49145 with 1,000 synthetic orders. Both consoles showed wo-1000 accepted, running, $1 of $40, zero fixes, low risk, policy approval, PR 42 and Temporal history.
V1 showed 2%, tier $, one forbidden path and configured verification without the path or command. System showed UTC probe time and Temporal UI. Jaeger construction and filtering used fixtures only. No live Jaeger or external navigation.

At 360 × 780 the document stayed 360 px wide. Arrow keys moved the results from 0 to 80 px and back. Tab and Enter opened wo-1000.
A one-shot failure refreshed before activation. Holding 503 until focused Retry received Enter restored 50 rows. Closing SSE after opening showed Reconnecting and Stale since.

Twenty navigation starts to populated fleet plus two animation frames, 50 rows per page, sorted milliseconds.
Nearest-rank p95 was **267 ms**, below 500 ms.

    45 46 46 47 47 48 48 48 48 48 48 48 48 50 50 50 67 114 267 377

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | Pass | main, Closes #96, project P10 / ADR-0015 / local-14, matching spec |
| 2 CI | Pass | Six checks passed on reviewed code |
| 3 Scope | Pass | Console, optional read metadata, tests and spec |
| 4 Invariants | Pass | Read-only, loopback diagnostics, unchanged contract and workflow |
| 5 Decisions | Pass | ADR-0015 and ADR-0023 stack, decision log regenerated cleanly |
| 6 Local | Pass | Full suites and isolated reruns above |
| 7 Spec | Pass | ADR-0024 coverage above |
| 8 Hygiene | Pass | P10 commit, clean diff check, no credentials or binaries |

## CI

- [work-item](https://github.com/tmorais/software-factory/actions/runs/50390494804/job/155466884729) — SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50390494812/job/155466885467) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50390494812/job/155466885258) — SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50390494812/job/155466885185) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50390494812/job/155466885229) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50390494812/job/155466884813) — SUCCESS
