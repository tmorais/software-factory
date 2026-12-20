# Proof of work: PR #150 (closes #63)

- Reviewed SHA: d4d5926fbab6ee24c4f71ed9a0679d00d6dcd5e2 (PR commit 839a2d2 plus merge of main to clear BEHIND). Base main.
- Date (UTC): 2026-12-20. Go 1.27.5, Python 3.15.3, Docker 29.10.2 / Compose v5.8.1.
- Verdict: changes-requested (decision record not aligned; see gate 5). Logs trimmed to final 300 lines plus FAIL/SKIP/panic lines.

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

## CI on reviewed SHA
agents, work-item pass; egress, go, images, compose-demo pending at time of writing (new head after merge of main). Prior head 839a2d2 all six green.

## Gates
1. Base/link: pass. Base main, Closes #63, project item has Pillar P03, ADR-0014, Step, Spec set; Spec line present.
2. CI: pending on new head; to be rechecked.
3. Scope: pass. Compose, Makefile target, tests, spec, local-profile doc only.
4. Invariants: pass. No workflow.go change, no charter/policy change, ADR-0020 networks asserted by test.
5. Decision hygiene: FAIL. Owner approved the SQLite choice and the question asked to align the decision record and row 4 in this PR. docs/specs/49-self-hosting.md row 4 (line 44) and the orchestration row (line 37) still say Postgres-backed Temporal; ADR-0007/ADR-0014 orchestration entries unchanged; no ADR records the SQLite choice.
6. Local suite: pass (table above).
7. Spec match: pass. Both scenarios have a referencing, passing test.
8. Hygiene: pass. No secrets; commit cites P03 and ADRs.
