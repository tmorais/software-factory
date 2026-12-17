# Self-hosting kill switch • PR #82

Issue #71 · P08 · ADR-0012 · 2026-12-17 UTC

Reviewed `3ede1ee550bf629bb3394464a67fc8654f97a1bd` against merge base `3cebfc1c2ab45c2f50bcf22748fd9aff1dd5049e`.
Go 1.27.5 darwin/arm64, Python 3.9.6 system and 3.14.8 test environment, Docker 29.10.2.

## Verification
| Command | Exit | Passed | Failed | Skipped | Duration |
|---|---:|---:|---:|---:|---:|
| make lint | 0 | 1 | 0 | 0 | 1s |
| make test | 0 | 431 Go + 116 Python | 0 | 0 | 20s |
| make test-e2e | 0 | 1 | 0 | 0 | 9s |
| make test-pg | 0 | 68 | 0 | 0 | 2s |

Go totals include subtests. Postgres was available to both unit and explicit database runs on localhost port 55082. The reviewer removed its temporary database afterward. Logs retain the last 300 lines and every FAIL, SKIP or panic line. Raw logs remain local.

## Spec trace
[Spec 71](../../specs/71-self-hosting-kill-flag.md)

| ID | Given, when and expected result | Test | Location | Result |
|---|---|---|---|---|
| S71-1 | Enabled flag on self target stops agent and emits halted event. Mixed case matches. | TestSelfHostingFlagHaltsBeforeAgent, TestKilledForRepo | internal/playbook/selfhost_kill_test.go:37, internal/killswitch/selfhost_test.go:10 | PASS |
| S71-2 | Other target lands with flag on. | TestSelfHostingFlagLeavesOtherReposAlone | internal/playbook/selfhost_kill_test.go:77 | PASS |
| S71-3 | Missing flag returns killed and error for self. Other targets bypass lookup. | TestKilledForRepoMissingFlagReportsError, TestKilledForRepo | internal/killswitch/selfhost_test.go:43,10 | PASS |
| S71-4 | Both enabled, global reason wins. | TestGlobalKillWinsOverSelfHostingFlag | internal/playbook/selfhost_kill_test.go:86 | PASS |
| S71-5 | Enabled definition defaults off and self runs land. | TestSelfHostingFlagDefinedOffInFlagd, TestSelfHostingFlagOffLetsSelfRepoRun | internal/killswitch/selfhost_test.go:66, internal/playbook/selfhost_kill_test.go:96 | PASS |
| S71-6 | Mid-run flip halts before Auto-Fix or land. | TestSelfHostingFlagToggledMidRunHaltsBeforeAutoFix, TestSelfHostingFlagToggledMidRunHaltsBeforeLand | internal/playbook/selfhost_kill_test.go:50,64 | PASS |
| S71-7 | Hybrid flag changes stop subsequent stages, preserve spend and prevent push, including Auto-Fix. | TestHybrid | internal/agenthttp/hybrid_test.go:39 | PASS |

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Link | PASS | main, one closing issue #71, project 2 P08, ADR-0012, self-hosting, matching spec. |
| 2 CI | PASS | Six green checks at the reviewed head, linked below. |
| 3 Scope | PASS | Only scoped repo flag, activity, wiring, hybrid checks, tests and spec. Queued Lander recheck remains outside spec 71. |
| 4 Invariants | PASS | Fail-closed lookup, global priority and versioned Temporal activity order. No charter, budget or contract changes. |
| 5 Decisions | PASS | Existing flagd stack. Decision index regenerated without changes. |
| 6 Verification | PASS | Four independent runs and green compose-demo. |
| 7 Coverage | PASS | Seven tagged scenarios passed. |
| 8 Hygiene | PASS | ADR-0012 cited. No secrets, binaries or implementer proof changes. |

## CI at reviewed head
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50164200996/job/154694920335) SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50164200971/job/154694923493) SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50164200971/job/154694924119) SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50164200971/job/154694924127) SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50164200971/job/154694923966) SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50164200971/job/154694923982) SUCCESS
