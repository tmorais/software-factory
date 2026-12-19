# PR #148 for Issue #147 · 2026-12-19 UTC

Reviewed 91031088b7bb8baed00ffd2c47d65a038de3a125 against 48107d11279660ce976bfd0c36ba18c1a2b044d2.
Go 1.27.5 darwin/arm64, Python 3.9.6 (venv 3.14.8), Docker 29.10.2.

| Command | Exit | Result (pass / fail / skip) | Seconds |
|---|---|---|---|
| make setup-agents | 0 | setup complete | 9 |
| make lint | 0 | clean | 2 |
| make test | 0 | Go 414 / 0 / 28, Python 133 / 0 / 0 | 33 |
| make test-e2e | 0 | 1 package / 0 / 0 | 15 |
| make test-pg | 0 | 68 / 0 / 0 | 3 |

Go counts include subtests from a separate JSON run. All 27 database skips passed by name against isolated Postgres on port 55148. TestStartRefusesBusyConsolePort skipped because 18088 was busy. Its first isolated retry lacked curl and skipped. With curl installed it passed in Docker. No required test remains unverified. No model or AWS calls needed. Logs include the last 300 lines and all FAIL, SKIP and panic matches.

| Scenario | Given / when / then | Test in agents/tests/test_diary.py | Result |
|---|---|---|---|
| S147-1 | Extract retries and preserve reasons and references | test_attempts L19 | pass |
| S147-2 | Rebuild hostile and partial logs and retain unknowns without secrets | test_partial_and_private L46 | pass |
| S147-3 | Group duplicates and publish at three distinct issues | test_threshold L79 | pass |
| S147-4 | Repeat generation and refresh after evidence changes | test_refresh L93 | pass |

| Gate | Evidence | Result |
|---|---|---|
| Tracking and scope | #147 in review, P13, ADR-0024, P13-diary-1, docs/specs/147-task-diary.md | pass |
| Invariants and decisions | P13-D01/D02 offline advisory only. No model, policy, guardrail or runtime changes. Decision log unchanged. | pass |
| Local suites | Commands above and four focused tests | pass |
| Spec and evidence | Two identical rebuilds from 31 issues. All citations resolve. Race 4, database 3, JSON 8, ports 10. Unknown exits 29 of 155. | pass |
| CI | [Five jobs](https://github.com/tmorais/software-factory/actions/runs/50436352492) and [work-item](https://github.com/tmorais/software-factory/actions/runs/50436352452) | pass |
