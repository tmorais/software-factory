# Proof of work: PR #185 (closes #182)

- Reviewed SHA: 06dd6da98d3f85f1f3f15b194308401ce22e8dba (base main merge-base 2d2a9a1c7f66, branch updated from main by reviewer)
- Date (UTC): 2026-12-20
- go1.27.5 darwin/arm64; Python 3.9.6 (system; agents venv used for pytest); Docker 29.10.2
- Memory check (P13): .proofs/memory/patterns.md absent, so read docs/diary/lessons.md from origin/main. Lessons applied: run make test-pg on a dedicated port (55185) and check the pg log for skips (none); advisory only.
- Logs trimmed to the last 300 lines plus any FAIL/SKIP/panic lines.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | all Go packages ok; pytest 194 passed |
| make test-e2e | 0 | ok (6.7s) |
| make test-pg (rv-pg-185, port 55185) | 0 | all packages ok, 0 skips |

## Spec trace (spec 155, bugfix; S182-1/S182-2 extend S155-2/S155-4)
| Scenario | Given / When / Then | Test | Result |
|---|---|---|---|
| S182-1 (S155-2) | unreadable regular log / stage_proof / ProofError, no hash, no path or canary in message | agents/tests/test_factory_proof.py:148 test_unreadable_log | pass |
| S182-2 (S155-4) | read failure at verification / verify_publication / ProofError, no canary | agents/tests/test_factory_proof.py:169 test_verify_read_error | pass |

## CI on reviewed SHA
All green: go, agents, compose-demo, egress, images, work-item (run https://github.com/tmorais/software-factory/actions/runs/50667833759).

## Gates
1. Base/link: pass. Base main, Closes #182, project item has P09, ADR-0025, step self-hosting, Spec docs/specs/155-proof-bundle.md matching PR body (bugfix against existing spec, as the issue states).
2. CI: pass. See above.
3. Scope: pass. Diff is factory_proof.py, its tests and two spec lines.
4. Invariants: pass. No contract, charter, workflow, kill-switch, policy or guardrail files touched.
5. Decision hygiene: pass. No new technology, no ADR, no decision-log edit.
6. Local suite: pass. See commands.
7. Spec match: pass. Both scenarios tagged and passing; spec updated in the same PR.
8. Hygiene: pass. No secrets or binaries; commit cites P09 and #182.
