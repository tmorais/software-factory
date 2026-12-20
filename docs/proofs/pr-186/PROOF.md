# Proof of work: PR #186 (closes #180)
- Reviewed SHA: 87fee8ec8502d54e40b3a3947d8d0f0cd9f2e245; merge base: e8be0b36dc97bb305866160445e85dd4eb3fd50f; date (UTC): 2026-12-20
- go1.27.5 darwin/arm64; Python 3.9.6 (agents venv built by make setup-agents); Docker 29.10.2
- Logs trimmed to last 300 lines plus every FAIL/SKIP/panic line. Raw logs are local only.
- P13 memory check: .proofs/memory/patterns.md absent, so read docs/diary/lessons.md from origin/main. Lesson applied: database skips revisited (run make test-pg on a disposable Postgres, reject skips); dedicated database port via scripts/reviewer-pg.sh.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | no findings (make-lint.log) |
| make test | 0 | all Go packages ok, 161 Python passed, 0 FAIL, 0 SKIP (make-test.log) |
| make test-e2e | 0 | ok, 0 skips (make-test-e2e.log) |
| make test-pg (rv-pg-186, port 55186) | 0 | all packages ok, 0 skips; container stopped (make-test-pg.log) |

## Spec trace (docs/specs/160-self-slot.md, exempt from new spec file: extends S160-2)
| ID | Given / When / Then | Tests | File:line | Result |
|---|---|---|---|---|
| S180-1 | first start committed, reply lost / SDK retry returns InvalidArgument / look up by Work Order ID, retain slot, record the run, no second start; keep reservation if lookup inconclusive | TestSelfStartOutcome (cases "committed first attempt then InvalidArgument retry": 202, Accepted, run-9, 1 slot; "InvalidArgument and inconclusive lookup keeps the slot": 502, Accepted, 1 slot) | internal/api/api_test.go:237 | PASS |
| S180-1 | same | TestTemporalStartErrors (every Temporal error, including InvalidArgument, passes through and is never ErrStartRefused) | internal/api/temporal_start_test.go:86 | PASS |
| S160-2 | definite refusal still releases | TestSelfStartOutcome "definite refusal releases" (fake ErrStartRefused) | internal/api/api_test.go | PASS |

## CI on reviewed SHA (all pass)
agents, compose-demo, egress, go, images: https://github.com/tmorais/software-factory/actions/runs/50661358591; work-item: https://github.com/tmorais/software-factory/actions/runs/50661358584

## Gates
1. Base/link: PASS. Base main; Closes #180; project item has P13, ADR-0025, step self-hosting, Spec docs/specs/160-self-slot.md matching PR body.
2. CI: PASS. All six checks green.
3. Scope: PASS. 4 files: spec scenario, temporal.go (drop classifyStart), two test files.
4. Invariants: PASS. Only tightens the self slot (fewer releases); no charter, kill switch, budget, workflow, forbidden_paths, cedar or credential change. The removed TestClassifyStart is replaced by TestTemporalStartErrors asserting the new contract; no assertion loosened. ErrStartRefused remains for definite refusals.
5. Decision hygiene: PASS. No new technology; decision-log untouched.
6. Local suite: PASS. See commands.
7. Spec match: PASS. S180-1 has tagged tests asserting its Then clause. Note: issue said exempt, PR extends the S160 spec instead, which is stricter.
8. Hygiene: PASS. No secrets or binaries; commit cites P13.
