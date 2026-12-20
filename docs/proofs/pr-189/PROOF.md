# Proof of work: PR #189 (issue #183)
- Reviewed SHA: f8efddfea55a71c493bc0f795647a1572677100d; merge base 3d5d1e4; date 2026-12-20 UTC
- go1.27.5, Python 3.9.6 (agents venv used for pytest), Docker 29.10.2
- Memory (P13): .proofs/memory/patterns.md at main bdd86bd, inputs unchanged (diff -- docs/proofs docs/diary clean). Lesson applied: "Database skips revisited" - checked pg.log for skips: 0.
- Logs trimmed to last 300 lines plus FAIL/SKIP/panic lines.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok; 194 Python passed, 0 skips |
| make test-e2e | 0 | ok |
| make test-pg (rv-pg-189, port 55189) | 0 | ok, 0 skips |

## Spec trace (exempt from new spec: bugfix extending docs/specs/155-proof-bundle.md)
| ID | Given/When/Then | Test | Result |
|---|---|---|---|
| S183-1 | non-object manifest or bad files / verify CLI / exit 1, safe diagnostic, empty stdout | agents/tests/test_factory_proof.py:233 test_cli (malformed loop asserts rc 1, out "", exact err) | pass |

## CI on reviewed SHA (all green)
run https://github.com/tmorais/software-factory/actions/runs/50671243166: agents, compose-demo, egress, go, images pass; work-item run 50671243164 pass.

## Gates
1 pass: base main, Closes #183, project fields set, Spec link matches. 2 pass: CI green. 3 pass: 3 files, minimal. 4 pass: no invariant touched. 5 pass: no new tech. 6 pass: table above. 7 pass: S183-1 tagged and passed. 8 pass: no secrets, commit cites P09/ADR.
