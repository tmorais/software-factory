# Proof of work: PR #187 (closes #158)

- Reviewed SHA: 17a266611df31129320a249a70c17bd79a1b7da9 (implementer cfdaac4 + update-branch merge of main 922f383)
- Merge base: 922f383877248ecf217bec07db4fc19d36717400
- Date (UTC): 2026-12-20
- go1.27.5 darwin/arm64; Python 3.9.6 (system; suites use agents/.venv); Docker available
- Logs trimmed to the last 300 lines plus every FAIL/SKIP/panic line (none found).

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok (all packages), Python 192 passed |
| make test-e2e | 0 | ok test/e2e |
| make test-pg (rv-pg-187, 127.0.0.1:55187, stopped after) | 0 | pass, 0 SKIP/FAIL |
| pytest tests/test_factory_review.py | 0 | 31 passed |
| go test ./internal/playbook -run TestFactoryReview | 0 | 2 passed |

## Spec trace (docs/specs/158-review-decision.md)
| Scenario | Given/When/Then | Tests | Result |
|---|---|---|---|
| S158-1 | 8 passing gates + frozen proof / submit / verify identity, verdict, SHA, digest on readback; stop on stale, killed, refused, ambiguous without retry | test_review_decision (test_factory_review.py:86), test_hold (:108, parametrized), test_incomplete (:153), test_no_retry (:174) | pass |
| S158-2 | missing/skipped/unasserted scenario / safety checks pass / name gap, reject, zero land | test_missing_coverage (test_factory_review.py:196), TestFactoryReviewReject (factory_review_test.go:32) | pass |
| S158-3 | unresolved escalation / no clearance + repeated gates / withhold, wait 72h, reject without landing | test_escalation (test_factory_review.py:213), TestFactoryReviewTimeout (factory_review_test.go:53) | pass |

## CI on reviewed SHA (all pass)
agents, compose-demo, egress, go, images, work-item: https://github.com/tmorais/software-factory/actions/runs/50664995248 and .../50664995232

## Gates
1. Base/link: pass. Base main, Closes #158, project item has Pillar P09, ADR-0025, Step self-hosting, Spec matches PR body; no docs/proofs change.
2. CI: pass. All six checks green at 17a2666.
3. Scope: pass. 4 files: helper, 2 tests, spec; matches issue.
4. Invariants: pass. No workflow, charter, policy, schema or guardrail files touched. Helper checks kill flags (class + self-hosting) before POST, fails closed. Trace tests carry no skipped assertions.
5. Decision hygiene: pass. No new technology; decision-log untouched.
6. Local suites: pass (table above), independent worktree, isolated Postgres.
7. Spec match: pass. S158-1..3 each have tagged, passing tests; payload shape verified against internal/api/decision.go (reason accepted, DecisionEvidence readback excludes reason).
8. Hygiene: pass. No secrets or binaries; commit cites P09, ADR-0025.

Memory (P13): .proofs/memory/patterns.md missing; read origin/main docs/diary/lessons.md. Applied: "database skips" (ran make test-pg, 0 skips) and "dedicated database port" (reviewer-pg.sh).
