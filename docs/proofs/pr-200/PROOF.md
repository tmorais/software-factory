# PR #200 · #196 · B1 review

Second review passed. The four test-only fixes at 6318cc9 wait for the durable human gate timer, clear the stopped worker’s sticky queue and recover the same run, PR, head and repair count. Three replay runs passed both repair paths. The kill tests check the flag, step, audit reason and zero agent calls. The exhaustion test now counts Lander calls. [First review](https://github.com/tmorais/software-factory/tree/fb07c30/docs/proofs/pr-200).

Reviewed 7946216005e306e46f7c1fc95908808229a41367 against 47e12b9c5af2ca8af86b511ed135d727a2cfc7c0 on 2026-12-21 UTC. Go 1.27.5 darwin/arm64, Python 3.9.6 (system), Python 3.14.8 (agents), Docker 29.10.2. P13 memory fallback docs/diary/lessons.md verified against PR #146 pg.log line 17. No live run, inference or AWS.

| Command | Exit | Passed / failed / skipped | Seconds |
|---|---|---|---|
| make lint | 0 | clean | 1 |
| make test | 0 | Python 196/0/0 | 37 |
| go test -count=1 -json ./... | 0 | Go including subtests 820/0/42 | 17 |
| make test-e2e | 0 | 1/0/0 packages | 11 |
| make test-pg (isolated 55200) | 0 | 112/0/0 including all 42 database skips | 2 |
| test/e2e go test -v -count=3 -tags compose -run 'Test(TemporalRestart\|SelfAdmissionRestart)$' | 0 | 6/0/0 | 98 |
| test/e2e go test -count=3 -v -run 'Replay\|Restart' | 0 | 3/0/0 top-level, history.log | 14 |

Logs retain the last 300 lines and every FAIL, SKIP or panic line. All reviewed checks passed in [CI](https://github.com/tmorais/software-factory/actions/runs/50792251543) (Go, agents, images, egress, compose-demo) and [work-item](https://github.com/tmorais/software-factory/actions/runs/50792251540).

## Spec trace

Paths below are relative to internal/ except test/e2e.

| Scenario | Given / When / Then | Test and location | Result |
|---|---|---|---|
| S114-1 | A2 feature / restart and approve / land verified head | TestApprovedHeadReplay test/e2e/e2e_test.go:130, TestSelfAdmissionRestart test/e2e/self_restart_test.go:75 | Pass, three repetitions. Audit checked separately. Live Done excluded. |
| S114-3 | Forbidden edit / queued approval / deny before land | TestForbiddenPathFailsBeforePush agenthttp/prepush_test.go:58, TestSelfForbiddenDenialOverridesQueuedApproval playbook/factory_review_test.go:83 | Pass |
| S114-5 | Kill or unreadable flags / next write / halt and audit flag and step | TestFeatureKillHaltsBeforeAgent, TestUnreadableFlagHaltsBeforeAgent and TestSelfHostingFlagToggledMidRunHaltsBeforeLand playbook/selfhost_kill_test.go:75,81,110, TestLandKillSwitchBeforeMerge lander/lander_test.go:478 | Pass, zero agent calls. |
| S114-6 | Failed spend / over cap / charge and halt | TestFailedAttemptBudget playbook/failed_attempt_test.go:60 | Pass for A3. A2 Auto-Fix spend assigned to B2. |
| S114-10 | Red checks / fix or exhaust / gate or fail with comment | TestSelfRedChecksAtA2 playbook/factory_review_test.go:105 | Pass with two configured retries. Zero Lander calls on exhaustion. |
| S114-12 | Fake adapter / submit self work / refuse | TestCreateAdapterAdmission api/api_test.go:116 | Pass |
| S114-13 | Head changes / repair / require fresh approval | TestUpdatedHeadNeedsApproval lander/lander_test.go:895, TestApprovedHeadReplay test/e2e/e2e_test.go:130 | Pass, fresh approval after repair |
| S114-14 | Unauthorized principal / decide / 403 and no signal | TestSelfDecision api/decision_test.go:38 | Pass |
| S114-16 | No decision / 72 hours / reject with comment and no land | TestFactoryReviewTimeout playbook/factory_review_test.go:63 | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | Closes #196 only. Project P13, ADR-0025, self-hosting and docs/specs/114-self-regression.md match. |
| 2 CI | Pass | Six checks green at reviewed head. |
| 3 Scope | Pass | Fourteen test files and nine B1 baseline cells. B2 untouched. |
| 4 Invariants | Pass | No runtime, workflow order, guardrail or verification changes. |
| 5 Decisions | Pass | No technology or blueprint change. |
| 6 Local | Pass | All local suites passed including three replay and restart repetitions. |
| 7 Spec | Pass | Nine B1 tags, replay stable and kill paths covered. |
| 8 Hygiene | Pass | P13 and ADR cited, no generated binaries or secrets. |
