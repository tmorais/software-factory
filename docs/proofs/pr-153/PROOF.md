# PR #153 · Issue #68 · Second review

**Hold for S68-5.** On 2026-12-19 UTC I reviewed `fcea888e092eabdff99bc5452c3820d1af0cb043` against merge base `62e867a30897c1c010c7bd6bfb256caccfd27bff`. Go 1.27.5 darwin/arm64, Python 3.9.6 (tests 3.14.8), Docker 29.10.2.

## Evidence

| Command | Exit | Passed | Failed | Skipped | Seconds |
|---|---:|---|---:|---:|---:|
| make lint | 0 | vet | 0 | 0 | 1 |
| make test | 0 | 20 Go packages, 133 Python | 0 | see rerun | 35 |
| go test -json ./... | 0 | 220 top-level | 0 | 10 Postgres | 22 |
| pytest -q with JUnit | 0 | 133 | 0 | 0 | 15 |
| make test-e2e | 0 | 1 package | 0 | 0 | 18 |
| make test-pg | 0 | 35 top-level | 0 | 0 | 2 |
| Focused Go rerun | 0 | 7 | 0 | 0 | 1.24 + 1.39 package times |
| Container CI overlay | 1 | 0 | 1 | 0 | 1.40 |

Claude Code used local Ollama qwen3.8:27b to launch fixed commands. Two extra script reads were denied. All commands ran with independent exit logs. Tests used fakes, isolated Postgres 17 and no inference. No live cutover or production history replay. Logs contain the last 300 lines plus failures, skips and panics. Full logs and temporary overlay retained locally.

## Spec trace

| Scenario | Given, action and expected outcome | Test and source under internal/ | Result |
|---|---|---|---|
| S68-1 | Red updated head, repair, recheck and require fresh approval | TestUpdatedHeadRepeatsReview playbook/lander_autofix_test.go:46, TestLandRedChecksAfterUpdateNeverMerge and TestUpdatedRequiredChecks lander/lander_test.go:320,513 | Pass |
| S68-2 | Limit, budget or kill stops repair | TestUpdatedHeadStops playbook/lander_autofix_test.go:89 | Pass |
| S68-3 | Legacy version or missing evidence stops, concurrent push survives | TestUpdatedHeadStops playbook/lander_autofix_test.go:89, TestUpdatedCheckMismatchIsNotFixable lander/lander_test.go:529, TestAutoFixRejectsMovedHead and TestAutoFixDoesNotOverwriteConcurrentPush agenthttp/runner_test.go:377,387 | Pass for tested paths |
| S68-4 | Buffered or delayed duplicates rejected, repaired SHA accepted | TestUpdatedHeadRejectsDuplicateApproval and TestUpdatedHeadRepeatsReview playbook/lander_autofix_test.go:135,46 | Pass |
| S68-5 | Optional failure with pending verification cannot trigger repair | TestUpdatedPendingRequiredWithOptionalFailure and TestUnknownRequiredStatusTimesOut lander/lander_test.go:542,553 pass with fake CI. TestReview153Container temporary overlay calls lander/lander.go:228 with cicontainer/ci.go:99–107 | Fail |

The overlay uses the container CI fixture with successful local verification, optional docs red and required verify pending. If verify then passes, reverify returns ChecksRedAfterUpdate for gh:docs. If it stays pending, reverify returns the same error for gh:timeout. Both paths precede the merge 405 filter.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 | Pass | main, closes #68, project 2 P07 ADR-0025 self-hosting, spec recorded |
| 2 | Pass | All six checks including compose-demo passed on reviewed SHA |
| 3 | Pass | Changes scoped to updated-head recovery |
| 4 | Pass | No contract, charter or kill-switch relaxation. A third review needs an owner decision |
| 5 | Pass | Decision log regenerated cleanly |
| 6 | Pass | Four required suites green, additional probe failed |
| 7 | Fail | S68-5 fails through the wired adapter |
| 8 | Pass | Diff and secret checks clean, implementation references P07 |

PR #154 has priority. Its 72b238d head conflicts in internal/agenthttp/runner_test.go. Recheck after integration.
