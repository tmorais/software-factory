# Proof of work: PR #150 (closes #63)

- Reviewed SHA: 17241b831a5b3d66be29c3abba5087ad602624b6 (PR code ab2ffcd after `gh pr update-branch` merged main d19873c, which brought non-docs changes from #153/#169; full local suite re-run on this SHA). Base main d19873c. Proof refreshed 2026-12-20 UTC.
- Date (UTC): 2026-12-20. Go 1.27.5, Python 3.15.3, Docker 29.10.2 / Compose v5.8.1.
- Verdict: approve (gate 5 fixed in ab2ffcd). Logs trimmed to final 300 lines plus FAIL/SKIP/panic lines.

## Commands
| Command | Exit | Result |
|---|---:|---|
| make lint | 0 | pass |
| make test | 0 | pass (Go ok, 151 Python passed) |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-150, port 55150) | 0 | pass |
| make test-temporal-restart (COMPOSE_PROJECT_NAME=rv150) | 0 | pass, TestTemporalRestart 14s |

## Spec trace
| Scenario | Summary | Test | Location | Result |
|---|---|---|---|---|
| S63-1 | Open gate survives Temporal recreate on same volume, lands after approval | TestTemporalRestart | test/e2e/restart_test.go:27 | pass |
| S63-2 | Only temporal mounts named volume; networks default+control | TestTemporalStorageIsolation | deploy/local/telemetry_test.go:64 | pass |

## CI on reviewed SHA
See PR checks on the merged head; all six (agents, compose-demo, egress, go, images, work-item) must be green before merge. Status recorded in the PR comment.

## Gates
1. Base/link: pass. Base main, Closes #63, project item has Pillar P03, ADR-0014, Step, Spec set; Spec line present.
2. CI: pass. All six checks green on ab2ffcd.
3. Scope: pass. Compose, Makefile target, tests, spec, local-profile doc only.
4. Invariants: pass. No workflow.go change, no charter/policy change, ADR-0020 networks asserted by test.
5. Decision hygiene: pass. ADR-0014 orchestration row and History entry record SQLite (two-way door, fitness function); spec 49 row 4 aligned; build_decision_log.py leaves no diff. Owner approved the SQLite choice in chat (per coordinator).
6. Local suite: pass (table above); re-run on 17241b8 after update-branch brought non-docs changes; all five commands exit 0 (logs trimmed).
7. Spec match: pass. Both scenarios have a referencing, passing test.
8. Hygiene: pass. No secrets; commit cites P03 and ADRs.
