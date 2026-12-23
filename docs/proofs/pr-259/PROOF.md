# Proof of work: PR #259 (closes #248)

- Reviewed SHA: `8d95701d84273ca44abc47ee0449fdbb5bfa86bb`
- Merge base: `f1b7e4afd1dc48da0a2b960680551bfb5fffd084` (main at review time)
- Date: 2026-12-23 (UTC)
- Tools: go 1.27.5 darwin/arm64; Python 3.14.11 (agents venv); Docker 29.10.2
- Route (ADR-0025): ordinary PR. Fresh read-only query of the live factory order table at 11:25 UTC: 12 orders, all
  target `tmorais/factory-sandbox`, all terminal, none mentions this repo, PR, branch or issue.
- P13 memory: `.proofs/memory/patterns.md` (reviewed main f1b7e4a, fresh). Lesson applied: a passing component is not a
  passing suite, so each suite exit is captured separately.
- Logs: each `<name>.log` holds the last 300 lines of its raw log plus any earlier `FAIL`, `SKIP` or `panic` lines,
  then the exit status.

## Commands

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | | 2s |
| `make test` | 0 | Go packages ok; Python 256 passed | 44s |
| `make test-e2e` | 0 | package ok | 17s |
| `make test-pg` (own Postgres `rv-pg-259`, stopped after) | 0 | 112 passed, 0 failed, 0 skipped | 2s |
| `go test -count=1 -json ./...` | 0 | 912 passed, 0 failed, 42 skipped (no DSN; all 42 passed in `make test-pg`) | |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 0 failed, 0 skipped | |
| `pytest -q --junitxml` in `agents` | 0 | 256 passed | 17.5s |
| `go test -race` on agenthttp, playbook, killswitch, factoryd | 0 | all ok | |

The four make suites ran at the same time; none failed or was rerun.

## Spec trace (`docs/specs/248-kill-before-push.md`)

| Scenario | Given / When / Then (short) | Test | Result |
|---|---|---|---|
| S248-1 | flag on during agent run (incl. A0 shadow) / agent finishes / no push, no PR, `KillSwitch` with flag and spend | `TestKillDuringAgentRunStopsPushAndPR`, `internal/agenthttp/kill_test.go:48` | pass |
| S248-2 | flag on once branch is remote / `EnsurePR` reached / no PR request, branch stays | `TestKillBetweenPushAndPROpensNoPR`, `kill_test.go:86` | pass |
| S248-3 | flag on during Auto-Fix / agent finishes / remote head unchanged | `TestKillDuringAutoFixStopsPush`, `kill_test.go:97` | pass |
| S248-4 | unreadable flag or no checker / about to push / no push, no PR | `TestUnreadableOrMissingKillSwitchStopsPush`, `kill_test.go:113` | pass |
| S248-5 | self-hosting flag on / other repo vs self repo / former pushes, latter does not | `TestSelfHostingFlagLeavesOtherReposAlone`, `kill_test.go:136`; self-hosting case at `kill_test.go:48` | pass |
| S248-6 | activity returns `KillSwitch` / workflow handles it / `halted`, not retried, charged once, audited | `TestKillInsideAgentStepHalts`, `internal/playbook/kill_push_test.go:29` | pass |
| S248-7 | `http` or `hybrid` mode / runner built / has checker, else error | `TestAgentModes`, `cmd/factoryd/hybrid_test.go:14` | pass |
| S248-8 | histories recorded before the change / replayed / succeeds | `TestPreKillPushReplay`, `test/e2e/e2e_test.go:318` | pass |

## Reviewer checks (scratch worktrees, not committed)

| Change made | Expected | Observed |
|---|---|---|
| `agentStep` also matches the old type `Killed` | both replay subtests fail | both failed with nondeterminism |
| Remove the check before `git push` | push tests fail | run, shadow, Auto-Fix, between, unreadable/missing and `TestHybrid/stop_push` failed |
| Remove the check before `EnsurePR` | S248-2 fails | failed |
| Replay both fixtures on f1b7e4a | pass | both passed |

- Paths: `commitAndPush` is the only push and serves `Run`, A0 shadow, `AutoFix` and hybrid; `Run` holds the only
  `EnsurePR` call. Both are guarded right before the write.
- No `workflow.GetVersion`: on the base only the Lander produced type `KillSwitch`, which reaches `Land`, not
  `RunAgent` or `AutoFix`. The new workflow branch is unreachable for earlier histories; the `Land` edit only extracts
  a helper with the same audit and finish order.
- Both fixtures were decoded recursively and scanned for host, user, home path, token and email patterns: no match.

## CI on the reviewed SHA

All pass: agents, compose-demo, egress, go, images
(https://github.com/tmorais/software-factory/actions/runs/51318068091), work-item
(https://github.com/tmorais/software-factory/actions/runs/51318200882).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`, closes only #248; project item has Pillar P09, ADR-0012, Step `kill-during-agent`, matching Spec |
| 2 CI | pass | six checks green on the reviewed SHA |
| 3 Scope | pass | checks before push and PR, `halted` handling, wiring, spec, tests and replay fixtures only |
| 4 Invariants | pass | switch only tightened and fails closed; spend charged before halting; determinism verified; no tests weakened |
| 5 Decision hygiene | pass | no new technology or reversed decision; decision log untouched |
| 6 Suites | pass | table above |
| 7 Spec match | pass | S248-1 to S248-8 covered and passing; no unspecified behaviour found |
| 8 Hygiene | pass | no secrets or binaries; commits cite P09 |

Owner approval for this kill-switch change:
https://github.com/tmorais/software-factory/issues/248#issuecomment-7989364870
("check the kill switch before every push and before opening the PR"). The diff stays within it: it adds checks and a
`halted` outcome, and changes no flag, default, timeout or budget.

Security gate: independent OWASP review passed on exactly the reviewed SHA (verdict in a PR comment).

## Not blocking

- A branch pushed just before the flag turns on may remain without a PR (spec 248, Limits). The name is
  `factory/<work-order-id>`. A low-priority follow-up could record it in the audit event.
- Not run by the reviewer: local image builds and compose smoke (CI `images`, `compose-demo` green), real flagd,
  real GitHub and local-model tests.
