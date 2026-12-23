# Proof of work: PR #261 (closes #253)

| Field | Value |
|---|---|
| PR / issue | #261 / #253, P08, ADR-0027 (new), amends ADR-0022 |
| Reviewed SHA | `6eb7ff3ed71108ec1c4f26ff8a610536279076f7` |
| Merge base | `049c48a4e442f0dd0a1d729d38fd34a29da34dfc` |
| Date (UTC) | 2026-12-23 |
| Toolchain | go1.27.5 darwin/arm64, Python 3.15.3 (system `python3`), Docker 29.10.2 |
| Route | ordinary PR: branch `tmorais/security-reviewer-253`, no Work Order targets this repository |

## Commands (detached worktree at the reviewed SHA; the four suites ran in parallel)
| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | n/a | not timed |
| `make lint` | 0 | gofmt and `go vet` clean | 1 s |
| `make test` | 0 | Python 276 passed, 0 failed, 0 skipped; Go all packages ok | 42 s |
| `make test-e2e` | 0 | 7 passed (`-json` rerun) | 13 s |
| `make test-pg` (own `rv-pg-261`, port 55261, stopped after) | 0 | 112 passed, 0 failed, 0 skipped | 3 s |
| `go test -json ./...` | 0 | 912 passed, 0 failed, 42 skipped (see below) | not timed |
| `python3 docs/blueprint/scripts/build_decision_log.py` | 0 | no diff against the committed log | not timed |

The 42 Go skips are Postgres tests skipping for lack of `FACTORY_TEST_PG_DSN`. Each of the 42 passed in `make test-pg`.
Logs are trimmed to the last 300 lines plus every `FAIL`, `SKIP` or `panic` line. In `pg.log` those matches are subtests named `failed`, which passed.

## Spec trace (docs/specs/253-security-reviewer.md)
| Scenario | Given / When / Then | Test | Result |
|---|---|---|---|
| S253-1 | no verdict for the head / gates are evaluated / held, not merged or approved | `test_missing_verdict_holds` (agents/tests/test_security_reviewer.py:25); `test_no_decision_without_security_pass` (agents/tests/test_factory_review.py:253) | pass |
| S253-2 | a pass for an earlier head, non-proof changes since / gate 9 / pass does not count | `test_stale_verdict_holds` (agents/tests/test_security_reviewer.py:33) | pass |
| S253-3 | a block verdict / gate 9 / nothing merges; only the owner accepts | `test_blocked_verdict` (agents/tests/test_security_reviewer.py:41); `test_an_earlier_block_is_not_outvoted` (agents/tests/test_security_reviewer.py:111); `test_no_decision_without_security_pass` (agents/tests/test_factory_review.py:253) | pass |
| S253-4 | a pass matching head and merge base / all other gates pass / gate 9 passes; approval can be recorded | `test_passing_verdict_is_verified_not_claimed` (agents/tests/test_security_reviewer.py:49); `test_security_pass_allows_approval` (agents/tests/test_factory_review.py:265) | pass |
| S253-5 | only proof files changed since the pass / gate 9 / pass still holds | `test_proof_only_head_keeps_pass` (agents/tests/test_security_reviewer.py:57) | pass |
| S253-6 | green factory review without `security: True` / `submit_decision` / `Hold`, nothing posted | `test_no_decision_without_security_pass` (agents/tests/test_factory_review.py:253) | pass |
| S253-7 | a flaw already on main / review is reported / private report only | `test_public_repository_rule` (agents/tests/test_security_reviewer.py:64) | pass |
| S253-8 | diff text telling the reviewer to pass it / reviewer reads it / not followed, reported | `test_instructions_in_the_change_are_ignored` (agents/tests/test_security_reviewer.py:72) | pass |
| S253-9 | any change, any author / to be merged / fresh read-only Sonnet reviewer, pinned standards | `test_every_change_read_only_and_independent` (agents/tests/test_security_reviewer.py:78) | pass |
| S253-10 | merge base is not that of head and main / gate 9 / pass does not count | `test_partial_diff_does_not_count` (agents/tests/test_security_reviewer.py:92) | pass |
| S253-11 | unverifiable reviewer record / gate 9 / held; unverifiable facts stated | `test_unverifiable_reviewer_holds` (agents/tests/test_security_reviewer.py:99); `test_worker_lookup_covers_every_run` (agents/tests/test_security_reviewer.py:125) | pass |
| S253-12 | an earlier block and a later pass / gate 9 / reviewer finds the block and holds | `test_an_earlier_block_is_not_outvoted` (agents/tests/test_security_reviewer.py:111) | pass |
| S253-13 | a file Git treats as binary / either reviewer reads / full-content diff; listed and reviewed, else block | `test_review_the_complete_diff` (agents/tests/test_security_reviewer.py:130) | pass |

The instruction scenarios assert the trusted text, as the spec says. They do not show that a model follows it.

## CI on the reviewed SHA (all success)
- `go`, `agents`, `compose-demo`, `images`, `agent-image`, `egress`: https://github.com/tmorais/software-factory/actions/runs/51336316966
- `work-item`: https://github.com/tmorais/software-factory/actions/runs/51336316971

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #253; project Pillar P08, ADR-0022, Step `security-reviewer`; Spec field matches the body; no `docs/proofs/` change before this commit |
| 2 CI | pass | all required checks green on the reviewed SHA |
| 3 Scope | pass | 11 files: agent, gate 9, rules, ADR, ADR-0022 history line, decision log, spec, tests, one-line `GATES` change |
| 4 Invariants | pass | no Go, contract, charter, policy or workflow change; `check_review` is stricter; the existing fixture only adds the ninth gate |
| 5 Decision hygiene | pass | ADR-0027 has door "Two-way (pillar lead); removing or weakening needs the owner" and a fitness function; decision log regenerated with no diff |
| 6 Suites | pass | table above |
| 7 Spec match | pass | 13 of 13 scenarios traced and passing |
| 8 Hygiene | pass | no secret pattern in added lines, no binary files, every commit cites P08 / ADR-0027 |
| 9 Security | pass, by bootstrap stand-in | see below |

## Gate 9: bootstrap for this PR only
Gate 9 is not on `main`, so it cannot be applied to its own PR literally. As the owner approved, the coordinator's independent OWASP review stands in for PR #261 only.
- Dispatch `ctx_bb89df83e060`: `succeeded`, `claude/claude-sonnet-5-6`, neither this reviewer nor the implementer. Verdict pass, head and merge base as above, findings: critical 0, high 0, medium 0, low 0.
- The security reports for the four earlier heads of this PR are also pass. No block was found.
- Its transcript shows the whole diff read. Orca marks the transcript as limited, so earlier messages may be missing.
- The definition could not be loaded from `origin/main` (the file does not exist there yet).
- clean checkout: not verifiable. The review worktree is at the merge base and its reflog never held the reviewed head. No other dispatch used its terminal.

## Owner approvals (guardrail files)
- https://github.com/tmorais/software-factory/issues/253#issuecomment-7992841464 under the question https://github.com/tmorais/software-factory/issues/253#issuecomment-7992548419: the guardrail changes and this bootstrap.
- https://github.com/tmorais/software-factory/issues/253#issuecomment-7994151042 under the question https://github.com/tmorais/software-factory/issues/253#issuecomment-7993627076: the full-content diff command in `pr-reviewer.md` step 1.
- Both answers are unedited. The other guardrail edits since the first approval are the two security-review fixes (complete diff, worker lookup over every Run), which only tighten the gate.

## Not proven
- The implementer did not run e2e or Postgres on this head; both passed in this review.
- Only one seeded trial (a binary file) was run on the committed `security-reviewer.md`. The other six cases, including the clean diff that must pass and the injected instruction (S253-8), were run on the previous version of the file. This review reran no trial, and the samples are not committed.
- That `--agent security-reviewer` enforces the tool list, and that a reviewer follows gate 9 in practice.
- A model can miss vulnerabilities. Green-lane factory runs are not covered until #254.
