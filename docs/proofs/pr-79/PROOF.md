# Proof of work: PR #79 (closes #59)

- PR: https://github.com/tmorais/software-factory/pull/79, issue #59, spec `docs/specs/59-reviewer-parallel-safety.md`
- Reviewed SHA: `e3985efd8b5b55d7924029bf7a4f82660882aa15` (branch head d7c8269 after `gh pr update-branch`); merge base c288e7b
- Date (UTC): 2026-12-14
- Toolchain: go1.27.5 darwin/arm64, agents venv Python (pytest), Docker 29.8.1, postgres:17-alpine on port 55079 (container rv-pg-79 started and stopped with the PR's own scripts/reviewer-pg.sh)
- Logs are the final 300 lines of each run (all shorter, nothing trimmed). Full raw logs stay on the reviewer machine.
- Guardrail PR: the owner decision comments on #59 and #79 were verified on GitHub (owner account, no agent markers).

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | pass: Go ok, 98 pytest passed, 0 failed, 0 skipped |
| make test-e2e | 0 | pass |
| make test-pg (PG_DSN to 127.0.0.1:55079) | 0 | pass: 3 packages ok; log shows host:port only, no DSN |

Extra checks: second `start 79` exits 3 ("already exists; not touching it"); `start '1;id'` exits 2 (N must be an integer); `stop 79` filters on name and label.

## Spec trace
| Scenario | Then (summary) | Test | File:line | Result |
|---|---|---|---|---|
| S59-1 | port = 55000 + N%1000 | test_port_is_derived_from_pr_number | agents/tests/test_reviewer_parallel_safety.py:39 | pass |
| S59-2 | busy port or name: exit 3, no stop/rm/kill/run; stop filters name+label | test_busy_port_fails_clearly_and_touches_no_container; test_existing_container_name_is_never_replaced; test_stop_only_targets_label_and_name_it_started | same:47, :60, :69 | pass |
| S59-3 | chain blocks commit on residue or skipped sanitize | test_sanitize_gate_blocks_commit_when_residue_remains; ..._when_sanitize_step_skipped; test_sanitize_gate_allows_commit_when_clean | same:82, :93, :103 | pass |
| S59-4 | make test-pg prints host:port, no DSN | test_make_test_pg_never_prints_the_dsn | same:114 | pass |
| S59-5 | owner-decision rule text present | review checklist: "Owner decisions" section in .claude/agents/pr-reviewer.md and AGENTS.md owner-only line | n/a | pass (text present) |

## CI on reviewed SHA
agents, compose-demo, egress, go, images, work-item: all pass. Run https://github.com/tmorais/software-factory/actions/runs/49218696455 (work-item: run 49218696473).

## Gates
1 pass (base main, closes #59) | 2 pass (CI green) | 3 pass (8 files, all in spec) | 4 pass (no existing reviewer gate removed; only the pg instructions and proof-commit step reworded) | 5 pass (ADR history lines, decision-log untouched) | 6 pass | 7 pass | hygiene pass
