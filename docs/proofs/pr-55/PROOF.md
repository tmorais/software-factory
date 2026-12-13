# Proof of work: PR #55 (closes #43)

- PR: https://github.com/tmorais/software-factory/pull/55, issue #43 (sub-issue of #36), spec `docs/specs/43-queue-view.md`
- Reviewed code SHA: `08efca6df342ba9993a7f49cc3d7180ddf055464`; merge base `a01fdaa`. The branch was then updated from main
  (`73456d1`, ADR-0024: docs, CI workflow, sanitizer; no Go code) to `3276f412dd07435f2f7060b7c5f455740dcd70cd`. The local suite ran on `08efca6`; the
  update brought no Go or Python source, so it was not re-run (CI was re-run on `3276f41`).
- Date (UTC): 2026-12-13
- Toolchain: go1.27.5 darwin/arm64, Python 3.9.6 (system; the agents venv runs the pytest suite), Docker 29.8.1, postgres:17-alpine
- Logs are the final 300 lines of each run (all are shorter, so nothing was trimmed). Full raw logs stay on the reviewer machine.

## Commands
| Command | Exit | Result |
|---|---|---|
| `make lint` | 0 | pass (go vet) |
| `make test` | 0 | pass: 16 Go packages ok, 60 pytest passed, 0 failed, 0 skipped |
| `make test-e2e` | 0 | pass (`test/e2e` ok, 2.9s) |
| `make test-pg` (throwaway postgres:17-alpine) | 0 | pass, 31 PASS lines, 0 FAIL, 0 SKIP |
| `go test -race -count=5 ./internal/queueview ./internal/lander ./internal/api` | 0 | pass, no flakes |

## Spec trace (all tests passed in the reviewer's run)
| Scenario | Then (summary) | Test | File:line | Result |
|---|---|---|---|---|
| S43-1 | holder, ordered waiters, position, wait_ms, waiting_total | TestQueueListsHolderWaitersPositionAndWait; TestQueueEndpointListsHolderAndWaiters | internal/queueview/queueview_test.go:23; internal/api/queue_test.go:40 | pass |
| S43-2 | work order read model carries own queue position; none if not queued | TestPositionOfAWorkOrder; TestWorkOrderReadModelCarriesQueuePosition | queueview_test.go:52; api/queue_test.go:64 | pass |
| S43-3 | empty queue: repos [] / one idle repo entry | TestEmptyQueue; TestQueueEndpointEmpty | queueview_test.go:76; api/queue_test.go:94 | pass |
| S43-4 | repos independent, sorted, filter | TestReposAreIndependent; TestQueueEndpointReposIndependent | queueview_test.go:90; api/queue_test.go:108 | pass |
| S43-5 | lifecycle via Lander; timeout/cancel removes waiter | TestLeaveRemovesWaiterAndHolderAndMovesOthersUp; TestLandFeedsQueueView; TestLandRemovesWaiterThatTimesOutOrIsCancelled | queueview_test.go:107; lander/queue_test.go:13, :58 | pass |
| S43-6 | scope "process"; fresh tracker empty; available:false without tracking lander | TestFreshTrackerIsEmptyAndProcessScoped; TestQueueUnavailableWithoutTrackingLander | queueview_test.go:128; api/queue_test.go:124 | pass |
| S43-7 | no computed history, points at existing metrics | TestQueuePointsAtExistingMetricsAndComputesNoHistory | api/queue_test.go:136 | pass |
| S43-8 | POST/PUT/PATCH/DELETE give 405; nil tracker writes are no-ops | TestQueueIsReadOnly; TestNilTrackerWritesAreNoOps | api/queue_test.go:153; queueview_test.go:138 | pass |
| S43-9 | 100 waiters/50 repos bounds, truncated flags, 400 on bad repo | TestSnapshotIsBounded; TestQueueEndpointBoundsAndValidation | queueview_test.go:146; api/queue_test.go:164 | pass |

## CI on 3276f41
Runs: https://github.com/tmorais/software-factory/actions/runs/49170998702 (agents, compose-demo, egress, go, images) and
https://github.com/tmorais/software-factory/actions/runs/49170998700 (work-item). All six checks passed.

## Gates
1. Base and link: pass. Base main, closes #43, project item has Pillar P07, ADR-0015, Step local-14, Spec link; body has `Spec:` line.
2. CI: pass, all required checks green on 3276f41.
3. Scope: pass. Only queueview, API queue read path, lander hook, wiring, spec and doc notes.
4. Invariants: pass. `internal/playbook` untouched; nil tracker no-op; Leave runs on acquire error (cancel, timeout) and via the wrapped release on every later exit (the existing `defer release()`); ordering and per-repo slot untouched.
5. Decision hygiene: pass. No new technology; ADR-0015 changelog line; decision-log not touched.
6. Local suite: pass (table above).
7. Spec match: pass (table above); no behaviour in the diff outside the spec.
8. Hygiene: pass. No secrets; commit cites ADR-0015.

Nit (not blocking): two adjacent `if err != nil` blocks after `acquire` in `internal/lander/lander.go`.
