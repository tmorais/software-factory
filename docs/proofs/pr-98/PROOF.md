# Proof of work: PR #98 (closes #92)

- PR: #98 "P10: live Fleet and Work Order refresh (#92)", issue #92, reviewed SHA 6a88e087b9ee5c21afce05cebab7d9dc313678f2
- Merge base: 58c9474049b3ce432594641ff828dc7e2591cbe9 (main at review time)
- Date (UTC): 2026-12-18
- Toolchain: go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd
- Logs are trimmed to the last 300 lines plus any FAIL/SKIP/panic line. Full raw logs are kept locally.

## Commands (detached worktree at the reviewed SHA)
| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | pass | 9s |
| make lint | 0 | pass | 1s |
| make test | 0 | pass (Go ok; pytest 116 passed) | 28s |
| make test-console | 0 | pass (50 tests, 0 fail, 0 skipped) | 1s |
| make test-e2e | 0 | pass | 8s |
| make test-pg (rv-pg-98, port 55098) | 0 | pass | 1s |

## Spec trace (docs/specs/92-live-console.md)
| Scenario | Summary | Test (console/test/live.test.mjs unless noted) | Result |
|---|---|---|---|
| S92-1 | open, status, resync reconcile | "S92-1 open, status and resync reconcile" :44 | pass |
| S92-2 | burst coalesced; filtered exit is absence | :67 | pass |
| S92-3 | detail refetches own id only | :89 | pass |
| S92-4 | stale response never overwrites newer | :95 | pass |
| S92-5 | disconnect shows stale, polls, recovers; backoff and fresh stream | :124, :151 | pass |
| S92-6 | focus follows link or neighbour | :167 | pass |
| S92-7 | only changed rows marked; region separate from form; toDom keeps attrs | :175, :215 | pass |
| S92-7b | recovery from error render replaces whole view | toDom attrs covered by :215; replace-whole rule is DOM-class code with no unit test (spec declares an owner-run browser check) | partial, accepted per spec |
| S92-8 | strip text in words; one digest per burst | :190 | pass |
| S92-9 | same-origin, read-only, one EventSource | :206 and console/test/security.test.mjs:86 | pass |

## CI on the reviewed SHA (all pass)
agents, compose-demo, egress, go, images, work-item: https://github.com/tmorais/software-factory/actions/runs/50298548476 and https://github.com/tmorais/software-factory/actions/runs/50298548516

## Gates
1. Base/link: pass. Base main, closes #92, project item has P10, ADR-0015, local-14 and Spec field docs/specs/92-live-console.md; Spec line in body.
2. CI: pass. All six checks green.
3. Scope: pass. Only console/ and the spec changed; no server, Caddy or CSP change.
4. Invariants: pass. No Go, contract, charter, kill-switch, budget or workflow change; read-only GET plus same-origin stream. The EventSource ban in security.test.mjs is narrowed to exactly one `new EventSource(` in components.ts, as the spec requires; the check still asserts.
5. Decision hygiene: pass. No new technology (native EventSource, ADR-0015/0023).
6. Local suite: pass. See table.
7. Spec match: pass with the S92-7b note above.
8. Hygiene: pass. No secrets or binaries; commits cite P10/ADR IDs.
