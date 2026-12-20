# Proof of work: PR #150 (closes #63)

- Reviewed SHA: ab2ffcd279498e07640d853e2be695cbeba6ce7f (re-review; code identical to d4d5926, where the suite below was run; d4d5926..ab2ffcd touches only docs: ADR-0014, spec 49, prior proof files). Base main 43ef131 (not behind).
- Date (UTC): 2026-12-20. Go 1.27.5, Python 3.15.3, Docker 29.10.2 / Compose v5.8.1.
- Verdict: approve (gate 5 fixed in ab2ffcd). Logs trimmed to final 300 lines plus FAIL/SKIP/panic lines.

## Commands
| Command | Exit | Result |
|---|---:|---|
| make lint | 0 | pass |
| make test | 0 | pass (Go ok, 133 Python passed) |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-150, port 55150) | 0 | pass |
| make test-temporal-restart (COMPOSE_PROJECT_NAME=rv150) | 0 | pass, TestTemporalRestart 14s |

## Spec trace
| Scenario | Summary | Test | Location | Result |
|---|---|---|---|---|
| S63-1 | Open gate survives Temporal recreate on same volume, lands after approval | TestTemporalRestart | test/e2e/restart_test.go:27 | pass |
| S63-2 | Only temporal mounts named volume; networks default+control | TestTemporalStorageIsolation | deploy/local/telemetry_test.go:64 | pass |

## CI on reviewed SHA ab2ffcd
agents pass (https://github.com/tmorais/software-factory/actions/runs/50641350438/job/156262027388), compose-demo pass (.../job/156262027403), egress pass (.../job/156262027635), go pass (.../job/156262027155), images pass (.../job/156262027395), work-item pass (https://github.com/tmorais/software-factory/actions/runs/50641350415/job/156262026530).

## Gates
1. Base/link: pass. Base main, Closes #63, project item has Pillar P03, ADR-0014, Step, Spec set; Spec line present.
2. CI: pass. All six checks green on ab2ffcd.
3. Scope: pass. Compose, Makefile target, tests, spec, local-profile doc only.
4. Invariants: pass. No workflow.go change, no charter/policy change, ADR-0020 networks asserted by test.
5. Decision hygiene: pass. ADR-0014 orchestration row and History entry record SQLite (two-way door, fitness function); spec 49 row 4 aligned; build_decision_log.py leaves no diff. Owner approved the SQLite choice in chat (per coordinator).
6. Local suite: pass (table above); no non-docs file changed since the run, so not re-run.
7. Spec match: pass. Both scenarios have a referencing, passing test.
8. Hygiene: pass. No secrets; commit cites P03 and ADRs.
