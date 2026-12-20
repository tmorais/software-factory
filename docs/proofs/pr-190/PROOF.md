# Proof of work: PR #190 (issue #162)

- Reviewed SHA: 11dcc925b14ab6abf82b6bdebe595f06b09a16b2 (after `gh pr update-branch`); merge base 645f190
- Date (UTC): 2026-12-20; go1.27.5 darwin/arm64; Docker 29.10.2; Python 3.12+
- Logs trimmed to last 300 lines plus every FAIL/SKIP/panic line.
- Memory (P13): `.proofs/memory/patterns.md` absent, so read `docs/diary/lessons.md` from origin/main. Lessons applied: run `make test-pg` on disposable Postgres via `scripts/reviewer-pg.sh` and check for skips; run the race detector on concurrent code.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok; 194 Python passed |
| make test-e2e | 0 | ok |
| make test-pg (rv-pg-190, port 55190) | 0 | pass, no SKIP/FAIL |
| go vet -tags compose + go test -race -tags compose -run 'Test(SelfAdmission\|Temporal)Restart$' (COMPOSE_PROJECT_NAME=rv190) | 0 | both PASS, 0 skips |

## Spec trace
| Scenario | Given / When / Then | Test | File | Result |
|---|---|---|---|---|
| S162-1 (and S109-7) | Durable Compose stack, workflow at human gate / racing mixed-case creates across API, worker and Temporal restart, volumes retained / same workflow and run IDs resume, no second self start, unrelated work reaches its gate, one new self admission wins after rejection | TestSelfAdmissionRestart (before/after) | test/e2e/self_restart_test.go:70-71 | PASS (self starts 1,1,1,2; losers 409 slot busy and absent from store) |

## CI on reviewed SHA (all pass)
agents, compose-demo, egress, go, images: https://github.com/tmorais/software-factory/actions/runs/50672739457; work-item: https://github.com/tmorais/software-factory/actions/runs/50672739494

## Gates
1. Base/link: pass. main; Closes #162; project fields set; Spec line matches.
2. CI: pass. All six green.
3. Scope: pass. Only test/e2e/restart_test.go (helper extraction, postgres port) and the new test.
4. Invariants: pass. Tests only; no charter, workflow, policy or guardrail changes; fake effects.
5. Decision hygiene: pass. No new technology; decision log untouched.
6. Local suite: pass. See table.
7. Spec match: pass. Scenario tagged and asserted; blockers #63/#150, #157, #159, #160 closed.
8. Hygiene: pass. No secrets or binaries; commit cites P13/ADR-0025.
