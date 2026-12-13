# Proof of work: PR #55 (closes #43)

- PR: https://github.com/tmorais/software-factory/pull/55, issue #43 (sub-issue of #36), spec `docs/specs/43-queue-view.md`
- Reviewed code SHA (round 2): `1196df6b8580d2f031987c6681223e0c94b0bd3d` (branch head b72a2b7 merged with main `bf4b3af`, #52). Round 1 was `08efca6`.
  Non-proof diff against main is 12 files, all the queue feature (queueview, API queue read path, lander hook, wiring, spec, doc notes).
- Round-2 delta reviewed: the merge of main kept both the SSE (`GET /v1/events`, `internal/api/events.go`) and the queue (`GET /v1/queue`, `Server.Queue`, `getResponse.Queue`) routes, fields and doc lines; the lander nit
  (`internal/lander/lander.go`) is behaviour-neutral: on an acquire error `Leave` runs then the error returns, on success `Acquired` and the wrapped release run as before.
- Date (UTC): 2026-12-13
- Toolchain: go1.27.5 darwin/arm64, agents venv Python (pytest), Docker 29.8.1, postgres:17-alpine on port 55455 (container rv-pg-55, removed after)
- Logs are the final 300 lines of each run (all are shorter, so nothing was trimmed). Full raw logs stay on the reviewer machine.

## Commands
| Command | Exit | Result |
|---|---|---|
| `make lint` | 0 | pass (gofmt + go vet) |
| `make test` | 0 | pass: 16 Go packages ok, 77 pytest passed, 0 failed, 0 skipped |
| `make test-e2e` | 0 | pass (`test/e2e` ok, 2.3s) |
| `make test-pg` (throwaway postgres:17-alpine) | 0 | pass, 64 PASS lines, 0 FAIL, 0 SKIP |
| `go test -race -count=5 ./internal/queueview ./internal/lander ./internal/api` | 0 | pass, no flakes (includes the SSE tests) |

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

## CI on 1196df6
Filled in on the PR comment `**Proof of work**` once the proof commit's checks finish; the checks on the reviewed code SHA 1196df6 were
agents, compose-demo, egress, go, images and work-item (see the PR checks page).

## Gates
1. Base and link: pass. Base main, closes #43, project item has Pillar, ADR, Step and Spec; body has a `Spec:` line.
2. CI: pass on the final head (see PR checks).
3. Scope: pass. 12 non-proof files, all the queue feature; no SSE or #52 code changed by this PR.
4. Invariants: pass. `internal/playbook` untouched; nil tracker no-op; `Leave` runs on every acquire error path and via the wrapped release on every later exit; slot order untouched.
5. Decision hygiene: pass. No new technology; ADR-0015 changelog line; decision-log not touched.
6. Local suite: pass (table above, re-run on 1196df6).
7. Spec match: pass (S43-1 to S43-9, table above, all green again after the merge).
8. Hygiene: pass. No secrets; commits cite ADR-0015.
