# PR #120 · Issue #95 · 2026-12-18 UTC

Reviewed ecc7fadf3ca3d6b9931df16308d4a8c164c0fb8e against merge base ff91c776373964620e18ffd83cccfe4e1acc7992.
Go 1.27.5 darwin/arm64, Python 3.9.6 (agent venv 3.14.8), Docker 29.10.2, Node 26.10.0.

| Command | Exit | Pass / fail / skip | Seconds |
|---|---|---|---|
| make setup-agents | 0 | setup succeeded | 8 |
| make lint | 0 | formatting and vet passed | 1 |
| make test | 0 | Go 443 / 0 / 28, Python 129 / 0 / 0 | 27 |
| make test-console | 0 | 69 / 0 / 0 | 2 |
| make test-e2e | 0 | 1 package / 0 / 0 | 8 |
| make test-pg | 0 | 68 / 0 / 0 | 2 |

Go counts include subtests from a JSON rerun. Database tests ran separately on port 55120.
Telemetry used fixtures. No live Jaeger, browser or inference exercise.

## Spec coverage

[Run details](../../specs/95-console-run-details.md)

| Scenario | Given, when and expected result | Test in console/test/details.test.mjs | Result |
|---|---|---|---|
| S95-1 | With optional fields, render available timings only | 21 queue displays only available timings and position | Pass |
| S95-2 | With matching telemetry, show metadata and trace | 32 agent metadata and matching trace are joined by Work Order ID | Pass |
| S95-3 | On missing or invalid telemetry, retain audit without error details | 42 telemetry gaps preserve audit and never echo server errors or other orders | Pass |
| S95-4 | With partial spans, retain zero and exclude unsafe links and arguments | 58 partial metadata preserves zero and redaction without leaking arguments or arbitrary links | Pass |

All logs fit within the final 300 lines. No failure or skip lines were removed.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | Pass | main, Closes #95, project P10 / ADR-0015 / local-14, matching spec |
| 2 CI | Pass | All six checks below passed on the reviewed head |
| 3 Scope | Pass | Run details, tests and spec only. Diff unchanged after updating from main. |
| 4 Invariants | Pass | Read-only UI, restricted trace links and no raw arguments. Workflow and contracts unchanged. |
| 5 Decisions | Pass | Existing ADR-0015 and ADR-0023 stack. Regeneration left the decision log unchanged. |
| 6 Local tests | Pass | All suites passed, including isolated database tests skipped by default in unit runs. |
| 7 Spec | Pass | All four ADR-0024 scenario tags and assertions verified above. |
| 8 Hygiene | Pass | P10 commit, clean diff check and no generated binaries or credentials. |

## CI

- [agents](https://github.com/tmorais/software-factory/actions/runs/50387149705/job/155455204696) — SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50387149898/job/155455204409) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50387149705/job/155455204716) — SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50387149705/job/155455204898) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50387149705/job/155455204264) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50387149705/job/155455204703) — SUCCESS
