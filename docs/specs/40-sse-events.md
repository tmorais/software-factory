# Spec 40: `GET /v1/events` (SSE live refresh)

| Field | Value |
|---|---|
| Issue | #40 (sub-issue of #36, Console v1) |
| Pillar / ADR | P10 / ADR-0015 (P10-D06), local-profile step 14 |
| Status | Approved |

## Problem
The Factory Console v1 must show a Work Order's status change within 5 s (ADR-0015 fitness function) without the
page polling every table. The API has no push channel.

## Behavior
`GET /v1/events` is a read-only Server-Sent Events stream (`Content-Type: text/event-stream`). Each time a Work
Order's stored record changes it sends one `status` event:

```
id: <cursor>
event: status
data: {"id":"wo-1","repo":"acme/x","work_class":"bugfix","autonomy_level":"A3","status":"running","run_id":"...","updated_at":"..."}
```

- The payload is the list `Summary` fields minus budget and the Temporal join. It has no prompts, tool arguments,
  audit attributes or file contents (ADR-0015 rule 3).
- `id` is an opaque cursor (`updated_at` + Work Order ID, the same encoding as the list cursor).
- Filters (query): `status`, `class`, `repo`, validated exactly as in `GET /v1/workorders`. Other parameters are ignored.
- On connect the server sends `retry: 3000` and a `: connected` comment, then streams. Without `Last-Event-ID` it
  starts from the newest record in the store: no history is replayed (the client loads `GET /v1/workorders` first).
- `Last-Event-ID` resumes: every record changed after that cursor is sent, oldest first. A malformed value is `400`
  before the stream starts. If more than 1000 records changed since the cursor, the server sends
  `event: resync` (data `{"reason":"too many changes"}`) and continues from the newest; the client re-fetches the list.
- Delivery is "latest state per Work Order": changes between two polls collapse into one event with the newest
  status. Events are never reordered. The audit timeline is the history.
- A `: keepalive` comment is sent every 15 s of silence.
- At most 32 concurrent streams (`Server.EventsMaxSubscribers`). The 33rd gets `503` with `Retry-After: 5` and a JSON problem.

## Design: poll the store, not LISTEN/NOTIFY
Chosen: each stream polls `Store.List(Since=cursor)` every 1 s (`Server.EventsPoll`) and emits records past the cursor.

| Option | For | Against |
|---|---|---|
| Poll `List(Since)` (chosen) | Works with `MemoryStore` and Postgres through the existing `Store` contract; no migration, no new store method, no dedicated connection; works when the writer (worker) and the API are different processes; resume by cursor falls out of the same query; 1 s is well inside the 5 s target | Up to 1 s latency; one cheap indexed query per stream per second, bounded by the 32-stream cap |
| Postgres LISTEN/NOTIFY | Instant | Postgres only, so the memory store needs a second mechanism; needs a trigger migration, a long-lived connection outside the pool, reconnect and missed-notification handling; no resume without a query anyway |
| In-process pub/sub from `UpdateStatus` | Instant | Fails when worker and API are separate processes; needs hooks in every writer |

The initial cursor is the newest `updated_at` read from the store, not the API clock, so clock skew between the API
and Postgres cannot drop events. Each stream runs in its own request goroutine: no background goroutines, so
disconnect (`r.Context().Done()`) ends all work. A store error during a poll is logged and retried on the next tick;
the stream stays open.

## Scenarios
| ID | Scenario |
|---|---|
| S40-1 | A connected client receives a `status` event when a Work Order's status changes, with the documented JSON fields |
| S40-2 | Initial connection: `text/event-stream`, `retry` and `: connected` sent immediately, and existing records are not replayed |
| S40-3 | `Last-Event-ID` resumes: only records changed after the cursor are sent, oldest first; a malformed value is 400; more than the row cap sends `resync` |
| S40-4 | A `: keepalive` comment is sent when no event occurs within the heartbeat interval |
| S40-5 | When the client disconnects the handler returns and no goroutine leaks |
| S40-6 | More than `EventsMaxSubscribers` concurrent streams: the extra one gets 503 with `Retry-After`; a slot frees when a stream ends |
| S40-7 | Filters `status`, `class`, `repo` limit events; an invalid filter is 400 |
| S40-8 | The stream works over `MemoryStore` and over Postgres (the shared `storetest` contract covers the `List(Since)` ordering the stream relies on) |
| S40-9 | Events contain no prompts, tool arguments, secrets or audit attributes (planted-secret test) |

## Out of scope
Per-tenant filtering and authentication (aws profile, behind SSO, ADR-0015); audit-event streaming; the web app itself.

## Open questions
None.
