# PR #193 · Issue #161 · P09 / ADR-0025

Reviewed f06b8c7476c9d32438dfcd464c4caaa6c60ea85c against 15851389fa625097ffc6348b8ad2fcd2cd3b1621 on 2026-12-21 UTC. Go 1.27.5 darwin/arm64, Python 3.9.6 (Python 3.14.8 for pytest), Docker 29.10.2.

**Second review.** The [first finding](https://github.com/tmorais/software-factory/pull/193#issuecomment-7896420583) is resolved. Recorded approval now permits a separate publication assignment for the same reviewer. Every retry rechecks the Work Order, repository, PR, head, reviewer and frozen digest. The fixture verifies one publication and one link across a failed Project write and repeated recovery, without replaying the decision. [Owner clearance](https://github.com/tmorais/software-factory/issues/161#issuecomment-7897316508) covers the [guardrail question](https://github.com/tmorais/software-factory/issues/161#issuecomment-7893980683). Updating from main changed none of the ten PR files.

| Command | Exit | Pass | Fail | Skip | Seconds |
|---|---|---|---|---|---|
| make lint | 0 | gofmt and vet | 0 | 0 | 1 |
| make test | 0 | 805 Go + 196 Python | 0 | 42 database | 36 |
| make test-e2e | 0 | 4 | 0 | 0 | 11 |
| make test-pg | 0 | 112 | 0 | 0 | 2 |

Counts include subtests from separate Go JSON runs. All 42 skipped names passed on isolated Postgres port 55193. Logs retain the last 300 lines and every FAIL, SKIP or panic line. Fixtures only. No live factory activity or cutover.

| Scenario | Given / When / Then | Test in agents/tests/test_factory_review_routing.py | Result |
|---|---|---|---|
| S161-1 / S112-7 | Classify ordinary, waiting and uncertain links before writes. Preserve ordinary proof, pinned squash and main CI. Dispatch Sonnet only for verified waiting work. | test_review_routing:61 | Pass |
| S161-2 / S112-8 | Given recorded approval, publish frozen evidence separately and reconcile only after merge with matching head and bytes. | test_publish_proof:94 | Pass. Invalid linkage and digest hold. Pending merge, moved head and changed bytes block completion. Recovery re-enters routing. |

| Gate | Result | Evidence |
|---|---|---|
| 1 Link | Pass | main, #161 only, Project P09 / ADR-0025 / self-hosting and matching docs/specs/161-review-guardrails.md |
| 2 CI | Pass | [work-item](https://github.com/tmorais/software-factory/actions/runs/50699872690) and [go, agents, images, compose-demo, egress](https://github.com/tmorais/software-factory/actions/runs/50699872778) |
| 3 Scope | Pass | Five files limited to routing, reviewer instructions, fixtures and spec |
| 4 Invariants | Pass | Lander owns factory merge. Owner approved the exact scope on #161 |
| 5 Decisions | Pass | Implements existing ADR-0025 without new technology |
| 6 Local | Pass | Four gates above |
| 7 Spec | Pass | Both child scenarios trace to passing tests above |
| 8 Hygiene | Pass | P09 and ADR cited, no secrets or binaries |
