# Proof of work: PR #53 (closes #40)

- PR: #53 `ADR-0015: GET /v1/events SSE for Console v1`; issue #40; spec `docs/specs/40-sse-events.md`
- Reviewed SHA: 0f3533e256127147f51e355b282da7bb77b2a733 (PR head after update-branch with main; PR's own 7-file diff unchanged since abb6087)
- Merge base: 73456d17cb151b6089e747a3154f726d15b5c92a
- Date (UTC): 2026-12-13
- Toolchain: go1.27.5 darwin/arm64, Python 3.13 (agents venv), Docker 29.8.1, postgres:17-alpine
- Logs are trimmed to the final 300 lines plus FAIL/SKIP/panic lines.

## Commands (run by the reviewer on 0f3533e)
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test (Go + pytest) | 0 | pass; pytest 77 passed |
| make test-e2e | 0 | pass |
| make test-pg (throwaway Postgres 17) | 0 | pass; includes TestPostgresStoreContract/ListSinceSeesStatusChange |
| go test -race -count=10 -run Events ./internal/api | 0 | 90 passes (9 tests x 10), 0 fail/skip/race |

## Spec trace
| ID | Scenario | Test | File | Result |
|---|---|---|---|---|
| S40-1 | status change pushed with documented fields | TestEventsStatusChangePushed | internal/api/events_test.go:132 | pass |
| S40-2 | text/event-stream, retry + connected, no replay | TestEventsInitialConnection | events_test.go:166 | pass |
| S40-3 | Last-Event-ID resume, 400, resync | TestEventsResume (4 subtests) | events_test.go:184 | pass |
| S40-4 | keepalive | TestEventsHeartbeat | events_test.go:240 | pass |
| S40-5 | disconnect leaks no goroutine | TestEventsDisconnectLeaksNothing | events_test.go:249 | pass |
| S40-6 | 32-stream cap, 503 + Retry-After, slot frees | TestEventsSubscriberLimit | events_test.go:275 | pass |
| S40-7 | filters, invalid is 400 | TestEventsFilters | events_test.go:294 | pass |
| S40-8 | memory store and Postgres | TestEventsOverMemoryStore; storetest ListSinceSeesStatusChange (pg run) | events_test.go:336; storetest.go:252 | pass |
| S40-9 | no prompts/secrets in events | TestEventsCarryNoSensitiveFields | events_test.go:344 | pass |

## CI on 0f3533e
agents, compose-demo, egress, go, images: pass (run https://github.com/tmorais/software-factory/actions/runs/49147140703); work-item: pass (https://github.com/tmorais/software-factory/actions/runs/49147140667).

## Gates
1. Base/link: pass (base main, closes #40, project item has Pillar P10, ADR-0015, Step local-14, Spec link; Spec line in body)
2. CI: pass (above)
3. Scope: pass (7 files: events handler, tests, storetest case, spec, two doc notes)
4. Invariants: pass (no workflow, charter, policy or contract change; read-only endpoint)
5. Decision hygiene: pass (no new technology; decision-log regenerates with no diff)
6. Local suite: pass (table above)
7. Spec match: pass (every scenario has a passing tagged test)
8. Hygiene: pass

## Design review notes
- Cursor tie-break: store Since is inclusive (`updated_at >=`), the handler filters strictly after (updated_at, id): no skip or duplicate at equal timestamps.
- No goroutines beyond the request; a subscriber counter with defer ends on context cancel; cap 32 and 1000-row resync bound enforced in code and tests.
- Polling cost: one indexed query per stream per second (index on updated_at, id), at most 32 streams.
- Payload: list-summary fields only.
