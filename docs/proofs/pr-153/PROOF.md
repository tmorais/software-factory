# Proof of work: PR #153 (issue #68, P06/P07, ADR-0025)

- Reviewed SHA: 6903144e31a3e38d957043e6c0e0628e20f4a8e0 (head d959bea merged with main f9eb961 via update-branch; earlier pass at e4be25e)
- Merge base: f9eb9616 (main, includes #169)
- Date (UTC): 2026-12-20
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3 (agents venv), Docker 29.10.2
- Round: third review, owner instructed no further review round. Earlier findings are listed below and were re-checked at this SHA.
- Logs are trimmed to the final 300 lines plus every FAIL, SKIP and panic line.

## Commands

| Command | Exit | Result | Seconds |
|---|---:|---|---:|
| make lint | 0 | pass | 1 |
| make test | 0 | all Go packages ok, 151 Python passed | 36 |
| go test -json ./... | 0 | 0 fail, 32 skip (Postgres-gated tests, no PG_DSN) | n/a |
| pytest -q --junitxml | 0 | 151 passed (agents suite, from make test) | 11 |
| make test-e2e | 0 | ok (in-process Temporal) | 6 |
| make test-pg (rv-pg-153, port 55153) | 0 | pgstore, pgaudit, lander ok, 0 skip | 2 |

## Spec trace (docs/specs/68-lander-autofix.md)

| Scenario | Summary | Tests | Result |
|---|---|---|---|
| S68-1 | Red updated head, repair, recheck, fresh approval | TestUpdatedHeadRepeatsReview (playbook/lander_autofix_test.go:46), TestLandRedChecksAfterUpdateNeverMerge (lander/lander_test.go:324), TestUpdatedRequiredChecks (:517), runner_test.go:206 | pass |
| S68-2 | Limit, budget or kill stops repair | TestUpdatedHeadStops (playbook/lander_autofix_test.go:89) | pass |
| S68-3 | Legacy version or missing evidence fails closed, concurrent push survives | TestUpdatedHeadStops, TestUpdatedCheckMismatchIsNotFixable (lander/lander_test.go:533), TestAutoFixRejectsMovedHead, TestAutoFixDoesNotOverwriteConcurrentPush (agenthttp/runner_test.go) | pass |
| S68-4 | Buffered or delayed duplicate approvals rejected, repaired SHA accepted | TestUpdatedHeadRejectsDuplicateApproval (playbook/lander_autofix_test.go:135), TestUpdatedHeadRepeatsReview | pass |
| S68-5 | Pending required check with optional failure never triggers repair; adapter-level | TestUpdatedPendingRequiredWithOptionalFailure (lander/lander_test.go:546), TestUnknownRequiredStatusTimesOut (:557), TestContainerLandingChecks (cicontainer/landing_test.go:21: required pending -> ChecksTimeout, required failed -> ChecksRedAfterUpdate with only gh:verify, unknown evidence -> RequiredChecksUnknown, optional-only failure lands) | pass |

## Earlier review findings, status at this SHA

| Finding | Status |
|---|---|
| Round 1 #1: duplicate first approval could land repaired head | Fixed: head-bound decisions, S68-4 tests pass |
| Round 1 #2: optional failure could authorize a fix | Fixed: CheckRun.isRequired confirmation, S68-5 lander tests pass |
| Round 2: container CI aggregate promoted optional or timeout failures to ChecksRedAfterUpdate (S68-5) | Fixed in d959bea: CI.ChecksForUpdate and adapter-level TestContainerLandingChecks pass |
| Round 2: runner_test.go conflict after #154 | Resolved, merge clean |
| Residual, not blocking | Live GitHub isRequired enforcement is only tested with a fake server (PR body discloses; broader proof is #111) |

## CI on a7a6745 (proof commit before the final update-branch; final head rechecked below) (run https://github.com/tmorais/software-factory/actions/runs/50640878955)

agents pass, compose-demo pass, egress pass, go pass, images pass, work-item pass.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, Closes #68, project item has P07, ADR-0025, step self-hosting, Spec field set |
| 2 CI | pass | six checks green on reviewed SHA including compose-demo |
| 3 Scope | pass | changes limited to updated-head recovery (lander, forge, cicontainer, agenthttp, playbook) |
| 4 Invariants | pass | no contract or charter change; kill and budget checks kept in the repair loop; versioned via workflow.GetVersion; no time.Now, randomness or goroutines in workflow.go |
| 5 Decision hygiene | pass | no new technology; decision log script produces no diff |
| 6 Full local suite | pass | lint, test, test-e2e, test-pg all exit 0 |
| 7 Spec match | pass | S68-1 to S68-5 each have passing tests |
| 8 Hygiene | pass | no secrets or binaries; commits cite P07 and ADR-0025 |

## Re-verification after second update-branch

Main advanced to f9eb961 (#169, scripts/factory_proof.py, agents/tests). Lint, make test (151 Python), test-e2e and test-pg were rerun at 6903144 and all exited 0. Main CI on f9eb961 was green before the update.
