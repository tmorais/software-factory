# Proof of work: PR #52 (closes #50), review round 2

- Reviewed SHA: adb9276f1a794582cc38e16b8118694bde36037c (round-1 head 98c99af merged with main 73456d1)
- Merge base: 73456d17cb151b6089e747a3154f726d15b5c92a (main)
- Date (UTC): 2026-12-13
- Toolchain: go1.27.5 darwin/arm64, Python 3.14.8 in agents/.venv (host python3 3.9.6), Docker 29.8.1
- Postgres: throwaway postgres:17-alpine, container rv-pg-52, port 55452
- Logs are trimmed to the final 300 lines plus every FAIL/SKIP/panic line (none occurred; no log exceeded 300 lines).
- This replaces the round-1 proof (round 1 recorded a spec FAIL at 154c9fc).

| Command | Exit | Result | Duration |
|---|---|---|---|
| make lint | 0 | pass (gofmt clean, go vet clean) | <1s |
| make test (test-go + test-agents) | 0 | Go: 15 packages ok, 0 fail; pytest 77 passed | 5s + 9s |
| make test-e2e | 0 | ok (real in-process Temporal) | 7s |
| make test-pg (port 55452) | 0 | pgstore, pgaudit, lander ok; 0 FAIL, 0 SKIP | 3s |

## Spec trace (docs/specs/50-terminal-metrics-idempotent.md)
| Scenario | Given/When/Then | Test | File:line | Result |
|---|---|---|---|---|
| S50-1 | running then landed: duration observed once with status and class | TestOnTerminalFiresOnFirstTransition | internal/playbook/activities_terminal_test.go:49 | pass |
| S50-2 | same landed update delivered twice: observed once | TestOnTerminalNotRepeatedOnRetry | internal/playbook/activities_terminal_test.go:59 | pass |
| S50-3 | update to running: nothing observed | TestOnTerminalIgnoresNonTerminal | internal/playbook/activities_terminal_test.go:68 | pass |
| S50-4 | Get and SetStatus fail: no panic, nothing observed, store error returned | TestOnTerminalStoreUnavailable | internal/playbook/activities_terminal_test.go:76 | pass |

Spec vs diff: the round-1 gap is closed. "Known limits" now states the duration is at-most-once and that a sample is lost
if SetStatus succeeds and the activity then fails. Every behaviour in activities.go (observe only on a non-terminal to
terminal transition, skip when the previous record is unreadable, SetStatus error still returned, OnStatus untouched)
is described. The zero-CreatedAt skip is carried over unchanged from the existing code.

## CI on adb9276
go (https://github.com/tmorais/software-factory/actions/runs/49171032960/job/151261642904), images (.../job/151261642952),
agents (.../job/151261642843), compose-demo (.../job/151261642841), egress (.../job/151261642587): pass, all under run
https://github.com/tmorais/software-factory/actions/runs/49171032960. work-item: pass
(https://github.com/tmorais/software-factory/actions/runs/49171032947).

## Gates
1. Base/link: pass. Base main, closes #50 only; project item has Pillar P10, ADR-0019, Step local-14, Spec set; body has Spec line; only docs/proofs change is the reviewer's own.
2. CI: pass, all 6 checks green on adb9276.
3. Scope: pass. ADR-0019 wording, activities.go, test, spec; workflow.go untouched.
4. Invariants: pass. No contract, charter, kill switch, budget, forbidden_paths or credential change.
5. Decision hygiene: pass. No new technology; build_decision_log.py leaves no diff.
6. Local suite: pass (table above).
7. Spec match: pass. S50-1..S50-4 each tagged and passing; spec describes all diff behaviour.
8. Hygiene: pass. No secrets; commits cite ADR-0019.

Verdict: merge.
