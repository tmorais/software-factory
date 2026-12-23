# Proof of work: PR #262 (closes #256): approved

| Item | Value |
|---|---|
| PR / issue | #262 / #256 |
| Reviewed SHA | `49fca4378f90d374af5a3d010e6351067d49b346` |
| Merge base | `2079bf7924086624295cda78e1daa159bb4ad2e6` |
| Date (UTC) | 2026-12-23 |
| Toolchain | go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2 |
| Verdict | **all gates pass** |

`49fca43` is the reviewer's earlier proof head `95af3a0` merged with `main` `2079bf7` (#301, `deploy/local` only).
Its tree equals a clean `git merge-tree` of the two, and the PR's own changes outside `docs/proofs/` are the same as
at `90b7926`, where the test bodies, mutation and path review were done. All suites were run again.

This replaces the earlier proof at `6fa442c`, which requested changes (concurrent `edit_file` calls lost edits).
Logs are the last 300 lines of each run of this review.

Memory (P13): `.proofs/memory/patterns.md` (reviewed main f1b7e4a) failed the freshness check, so the source is
`docs/diary/lessons.md`. Lessons used: targeted race checks, "database skips revisited" (every skip matched to a
Postgres pass) and a dedicated database port. The freshness check was completed after the suites had started.

Route (ADR-0025): ordinary. A read-only query of the factory order store, repeated before the merge, found 17 orders, all
for `tmorais/factory-sandbox`, none mentioning this repository, PR, issue, branch or head.

## Commands (all on `49fca43`)

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | installed | 2 s |
| `make lint` | 0 | clean | under 1 s |
| `make test` | 0 | Go packages ok; Python 354 passed, 0 failed, 0 skipped | 39 s |
| `make test-e2e` | 0 | ok | 14 s |
| `make test-pg` (`rv-pg-262`, port 55262) | 0 | 112 passed, 0 failed, 0 skipped | 2 s |
| `go test -count=1 -json ./...` | 0 | 915 passed, 42 Postgres skips, all 42 passed in `test-pg` | not timed |
| `go test -race -count=3 ./internal/risk/rules` | 0 | ok | not timed |

Run at `90b7926` only: removing `SequentialToolExecutor` makes both S256-12 tests fail.

## Spec trace (`docs/specs/256-agent-tools.md`)

Paths: `T` = `agents/tests/test_workspace_tools.py`, `O` = `agents/tests/test_tool_order.py`,
`R` = `internal/risk/rules`.

| Scenario | Given / When / Then | Test(s) | Result |
|---|---|---|---|
| S256-1 | mixed files / search / path and line, only regular text files | `test_search_reports_file_and_line` T:45 | pass |
| S256-2 | forbidden files, symlinks / search / no leak, direct paths refused | `test_search_never_leaks_forbidden_or_outside_content` T:62 | pass |
| S256-3 | over the limits / search / bounded, says what was cut | `test_search_output_and_work_are_bounded` T:82 | pass |
| S256-4 | a file / ranged read / requested lines, continuation note, refusals | `test_read_file_ranges` T:112, `test_read_file_cuts_large_files_and_says_how_to_continue` T:131 | pass |
| S256-5 | `old` occurs once / edit / only that text, CRLF and mode kept | `test_edit_file_replaces_one_exact_occurrence` T:151 | pass |
| S256-6 | edit cannot apply / edit / error, bytes unchanged | `test_edit_file_failure_changes_nothing` T:174, `test_edit_file_refuses_forbidden_and_escaping_paths` T:181 | pass |
| S256-7 | long file / `write_file` / refused and unchanged | `test_write_file_refuses_to_rewrite_a_large_file` T:192 | pass |
| S256-8 | `AGENTS.md` / build / bounded, labelled, cannot close the block | `test_agent_prompt_carries_bounded_repository_guidance` T:211, `test_guidance_for_this_repository_is_small` T:228, `test_unusable_guidance_adds_nothing` T:236 | pass |
| S256-9 | a Work Order / build each mode / tool lists and prompt | `test_tool_lists_per_mode` T:249 | pass |
| S256-10 | `AGENTS.md` change / rules scorer / `high` for every class | `TestAgentInstructionsAreHighRisk` R/rules_test.go:222 | pass |
| S256-11 | A3 dependency order / edits `AGENTS.md` / require-human | `TestAgentInstructionEditIsNotAutoLanded` R/gate_test.go:23 | pass |
| S256-12 | two changes in one turn / run / in order, both kept | `test_two_edits_in_one_turn_are_both_kept` O:73, `test_hybrid_writer_writes_do_not_overlap` O:83 | pass |

## CI on the reviewed SHA

`go`, `agents`, `compose-demo`, `images`, `agent-image`, `egress`: https://github.com/tmorais/software-factory/actions/runs/51416739016
`work-item`: https://github.com/tmorais/software-factory/actions/runs/51416758318
All must be successful before the merge; the merge comment records the result.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`, closes only #256; project Pillar P03, ADR-0010, Step `agent-tools`, Spec matches the PR body |
| 2 CI | pass | all checks green on the reviewed SHA |
| 3 Scope | pass | tools and guidance from the issue; the risk rule, ordered tool calls and long-file refusal are stated in the spec and close review findings or data loss |
| 4 Invariants | pass | file access stays in `kit/workspace.py`; no workflow, charter, contract, budget, kill-switch or policy change; `test_class_prompt.py` changes only for the one new prompt rule, recorded in spec 231 |
| 5 Decisions | pass | no new technology (`SequentialToolExecutor` ships with Strands); decision-log generator leaves the tree clean |
| 6 Suites | pass | table above |
| 7 Spec match | pass | table above; test bodies read against each Then clause |
| 8 Hygiene | pass | no secret pattern or binary in the diff; commits cite pillar or ADR IDs |
| 9 Security | pass | below |

### Gate 9 (ADR-0027)

- Dispatch `ctx_27bebf169520`: `succeeded`, `claude/claude-sonnet-5-6`, its terminal has no other dispatch.
- Transcript, paged forward from a first capture taken while it ran: loads `security-reviewer.md` from `origin/main`
  first, then reads the whole 1,436-line diff from merge base to head in three contiguous reads (tool output is
  clipped in the Orca record).
- Report header names repository, PR, dispatch, this head, merge base `2079bf7` and `Verdict: pass`
  (0 critical, 0 high, 0 medium, 2 low).
- Workspace `security-main` is at `2079bf7` and its reflog lacks the reviewed head. `clean checkout: not verifiable`.
- Other verdicts for this PR: block at `fe8c760` (its medium finding is fixed per the current report), passes at
  `6fa442c`, `6ec754f` (two runs) and `90b7926`. No block on the reviewed head.
- The remaining low finding from the blocking report (#263) was accepted by the owner:
  https://github.com/tmorais/software-factory/issues/256#issuecomment-8004870227, directly under the question
  https://github.com/tmorais/software-factory/issues/256#issuecomment-7995892141.

## Checks on the points of concern

- `search`, ranged `read_file` and `edit_file` resolve through the same forbidden and escape check as before;
  search never opens a symlink and drops forbidden files silently.
- Output is bounded: 40 matches and 4,000 characters for search, 8,000 characters per read, 4,000 of guidance.
- `write_file` refusing long files leaves new files and short files writable; long files change through `edit_file`.
- Guidance is labelled as unable to override the rules, and cannot close its block.
- #263 and #264 do not block. #263 is accepted by the owner; #264 needs a case-insensitive checkout, not the
  shipped Linux volume.
- Escalation: none. The risk rule only tightens policy and no guardrail file changes. One earlier review round
  requested changes; the hold at `6ec754f` was for the owner's answer, not a failed review.

Not run: a real model, and a live Compose stack of the reviewer's own (CI `compose-demo` is green).
