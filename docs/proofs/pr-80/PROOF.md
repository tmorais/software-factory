# Proof of work: PR #80 (closes #66)

- Reviewed SHA: a80b349d86e52616ee083538a79f7b2fe42128c9 (author head acb93be merged with main c288e7b by update-branch)
- Date (UTC): 2026-12-14
- Postgres: throwaway postgres:16, container rv-pg-80, port 55080
- Logs trimmed to the final 300 lines; no FAIL, SKIP or panic lines occurred.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | gofmt and go vet clean |
| make test | 0 | all Go packages ok; pytest 90 passed |
| make test-e2e | 0 | ok (real in-process Temporal) |
| make test-pg (port 55080) | 0 | pgstore, pgaudit, lander ok |
| go test -race -count=3 ./internal/playbook ./internal/agenthttp | 0 | ok, no races |

## Spec trace (docs/specs/66-failed-attempt-budget.md)
| Scenario | Test location | Result |
|---|---|---|
| S66-1 | internal/playbook/failed_attempt_test.go:49 | pass |
| S66-2 | internal/playbook/failed_attempt_test.go:63 | pass |
| S66-3 | internal/agenthttp/runner_test.go:363 | pass |
| S66-4 | internal/playbook/failed_attempt_test.go:71,81 | pass |
| S66-5 | internal/playbook/failed_attempt_test.go:93,105 | pass |
| S66-6 | internal/playbook/failed_attempt_test.go:115 | pass |
| S66-7 | failed_attempt_test.go:134,148; runner_test.go:279; agents/tests/test_failed_attempt_cost.py:48,55 | pass |
| S66-8 | agents/tests/test_failed_attempt_cost.py:39,61 | pass |
| S66-9 | internal/playbook/failed_attempt_test.go:160 | pass |

## Review notes
- workflow.go: new path gated by GetVersion("failed-attempt-budget"); old branches textually unchanged. No replay test exists in the repo.
- Unknown spend: 0.25 * max_usd, one constant (unknownAttemptFraction); max_usd > 0 is validated, so never negative.
- Non-blocking: a negative cost_usd reported by an agent is not clamped by the workflow (same as the success path today).
