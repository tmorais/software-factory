# Proof of work: PR #52 (closes #50)

- Reviewed SHA: 154c9fc0bad4954af92ed8bcf74066f78694d8e1; merge base: main at review time
- Date (UTC): 2026-12-13
- Toolchain: go1.27.5 darwin/arm64, Python 3.9.6 (host; agents use agents/.venv), Docker 29.8.1
- Logs are trimmed to the final 300 lines plus every FAIL/SKIP/panic line.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok, pytest 60 passed |
| make test-e2e | 0 | ok |
| make test-pg (throwaway postgres:17-alpine) | 0 | pass |

## Spec trace (docs/specs/50-terminal-metrics-idempotent.md)
| Scenario | Test | File | Result |
|---|---|---|---|
| S50-1 first terminal transition observed once | TestOnTerminalFiresOnFirstTransition | internal/playbook/activities_terminal_test.go:143 | pass |
| S50-2 retry records nothing | TestOnTerminalNotRepeatedOnRetry | internal/playbook/activities_terminal_test.go:153 | pass |
| S50-3 non-terminal observes nothing | TestOnTerminalIgnoresNonTerminal | internal/playbook/activities_terminal_test.go:162 | pass |
| S50-4 store unavailable: no panic, error returned | TestOnTerminalStoreUnavailable | internal/playbook/activities_terminal_test.go:170 | pass |

## CI on 154c9fc
agents, compose-demo, egress, go, images: pass (run https://github.com/tmorais/software-factory/actions/runs/49146332597); work-item: pass (https://github.com/tmorais/software-factory/actions/runs/49146332648).

## Gates
1 Base/link: pass (main, closes #50, project item has Pillar P10, ADR-0019, Step local-14, Spec set).
2 CI: pass.
3 Scope: pass (4 files, all on topic).
4 Invariants: pass (workflow.go untouched; no contract, charter, kill switch or budget change).
5 Decision hygiene: pass (ADR-0019 wording accurate; build_decision_log.py leaves no diff).
6 Tests: pass (table above).
7 Spec match: FAIL. All four scenarios are tagged and pass, but the spec does not state that the duration is now at-most-once (lost if SetStatus succeeds and the activity then fails).
8 Hygiene: pass.

Verdict: changes requested.
