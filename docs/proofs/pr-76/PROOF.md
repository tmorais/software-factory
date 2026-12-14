# Proof of work: PR #76 (closes #72, sub-issue of #49)

- Reviewed SHA: 7a5092e62d7feb159d75d5bb658294081af57af5
- Merge base: main at review time (branch updated with update-branch before review)
- Date (UTC): 2026-12-14
- Toolchain: go version go1.27.5 darwin/arm64; Python 3.9.6; Docker version 29.8.1, build 4a63305
- Logs are the full output of each command (all short, no FAIL, SKIP or panic lines).

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | pass (Go all ok, pytest 86 passed) |
| make test-e2e | 0 | pass |
| make test-pg (throwaway postgres:16 on port 55076) | 0 | pass |
| pytest -v agents/tests/test_flow_baseline.py | 0 | 9 passed |

## Spec trace (docs/specs/72-subagent-baseline.md)
| Scenario | Tagged test (agents/tests/test_flow_baseline.py) |
|---|---|
| S72-1 | test_per_pr_metrics |
| S72-2 | test_output_is_deterministic |
| S72-3 | test_pr_without_proof_is_flagged_not_dropped |
| S72-4 | test_unavailable_metrics_are_null_with_reason |
| S72-5 | test_no_secrets_or_personal_data, test_cli_from_snapshot_roundtrip_and_sanitizer |
| S72-6 | test_aggregates_median_p90 |
| S72-7 | test_review_rounds_count_only_changes_requested |
| S72-8 | test_fetch_uses_gh_only_and_counts_scenarios |

All nine tests passed in the reviewer's run (spec.log).

## Baseline checks
- sanitize_proof.py --check docs/baselines: clean.
- flow_baseline.py --from the committed snapshot reproduces the committed .md and .json byte-for-byte (cmp).
- Cost is null with a reason; spec counts are null with a reason for older-format specs; the wall-clock lower-bound caveat is present.
- Only `gh` read calls in --fetch; unit tests use no network.

## Gates
1. Base and link: pass (base main, Closes #72, project item has Pillar P11, ADR, Step, Spec)
2. CI: all six checks green on the reviewed SHA
3. Scope: pass (script, test, spec, three baseline files; no guardrail files)
4. Invariants: pass (no Go, contract or workflow change)
5. Decision hygiene: pass (no new technology, decision-log untouched)
6. Verification evidence: pass (table above)
7. Hygiene: pass (no secrets; commit cites P11 and ADRs)
