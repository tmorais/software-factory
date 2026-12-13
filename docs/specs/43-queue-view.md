# Spec 43: Queue position and wait (lander read path)

| Field | Value |
|---|---|
| Issue | #43 (sub-issue of #36, Console v1) |
| Pillar / ADR | P07, P10 / ADR-0015 (queue view), ADR-0004 (landing metrics) |
| Status | Draft |

## Problem
The Console v1 Queue view must show, per repo, who holds the landing slot, who waits, each Work Order's position and
how long it has waited (ADR-0015 view table, "Queue: position and wait per repo; data from the Lander, step 6").
Today the slot is a `Locker` (in-process `MemLocker` or Postgres advisory `PGLocker`) that cannot be listed, and the
only wait signal is the post-hoc `SlotWait` metric.

## Scope
- **In:** an in-process queue tracker (`internal/queueview`) that the `Lander` feeds around slot acquisition; a read
  interface the API depends on; `GET /v1/queue`; a `queue` field on `GET /v1/workorders/{id}`.
- **Out:** reordering, skipping or cancelling queue entries (the queue is read-only); landing behaviour and order
  (unchanged); the Console page itself (later v1 sub-issue); cross-process or cross-restart queue state; new
  historical aggregates (the existing OTel histograms are the source).

## Contract
`internal/queueview`: `Tracker` (`Enter`, `Acquired`, `Leave`, `Queue`, `Position`) implements `Reader`
(`Queue(ctx, repo) Snapshot`, `Position(ctx, workOrderID) (repo, Entry, ok)`). `lander.Lander.Queue *queueview.Tracker`
(nil = no tracking). The API depends only on `queueview.Reader`.

**`GET /v1/queue[?repo=owner/name]`** returns 200:
```json
{
  "available": true,
  "scope": "process",
  "as_of": "2026-12-13T12:00:00Z",
  "repos": [{
    "repo": "o/r",
    "holder": {"work_order_id": "wo-1", "pr": 7, "state": "landing", "since": "...", "slot_wait_ms": 1200, "held_ms": 5000},
    "waiting": [{"work_order_id": "wo-2", "pr": 8, "state": "waiting", "position": 1, "since": "...", "wait_ms": 3000}],
    "waiting_total": 1,
    "truncated": false
  }],
  "truncated": false,
  "metrics": {"endpoint": "/metrics", "slot_wait": "factory_lander_slot_wait_seconds", "land_duration": "factory_lander_land_duration_seconds"}
}
```
- Without `repo`: every repo with a holder or waiter, sorted by repo name. With `repo`: exactly that repo (empty
  `waiting`, no `holder` when idle). Repo names are matched case-insensitively and returned lower-case.
- `position` is 1-based among waiters in arrival order; the holder has no position (it is landing).
- `available:false` (and `repos:[]`) when the process has no tracking lander (`-lander=fake`, or an API-only factoryd).
- 400 for a malformed `repo`; 405 for any method other than GET.

**`GET /v1/workorders/{id}`** gains an optional `queue` object `{repo, state, position, since, wait_ms, ...}` (the same
entry shape plus `repo`), present only while that Work Order holds or waits for a slot in this process.

## Scenarios

### S43-1: Per-repo queue lists holder, waiters, position and wait
- **Given** o/r has WO-1 landing and WO-2, WO-3 waiting (arrived in that order)
- **When** `GET /v1/queue?repo=o/r`
- **Then** holder is WO-1 with `held_ms`; waiting is WO-2 (position 1) then WO-3 (position 2), each with `wait_ms` = now - arrival; `waiting_total` is 2
- **Test level:** unit (tracker) + unit (API)

### S43-2: A Work Order's read model shows its own position and wait
- **Given** WO-3 is the second waiter on o/r
- **When** `GET /v1/workorders/WO-3`
- **Then** the body carries `queue` with `state:"waiting"`, `position:2`, `wait_ms`; the holder shows `state:"landing"` and no position; a Work Order not in a queue has no `queue` field
- **Test level:** unit (API)

### S43-3: Empty queue
- **Given** nobody holds or waits for any slot
- **When** `GET /v1/queue` and `GET /v1/queue?repo=o/r`
- **Then** 200 with `available:true`, `repos:[]` for the first; for the second one entry with no holder and `waiting:[]`
- **Test level:** unit (API)

### S43-4: Repos are independent
- **Given** o/a has a holder and a waiter, o/b has only a holder
- **When** the queue is read for all repos and for each repo
- **Then** positions are per repo (o/b has no waiters), repos are sorted by name, a filter returns only that repo
- **Test level:** unit (tracker)

### S43-5: Lifecycle through the Lander (slot taken, released, wait cancelled)
- **Given** a `Lander` with a tracker and a held slot
- **When** a second Land waits, then the holder releases; separately a waiter's context is cancelled or times out
- **Then** the waiter is listed while it waits, becomes the holder (with `slot_wait_ms`) on acquire, and disappears on release; a cancelled or timed-out waiter is removed and later waiters move up
- **Test level:** integration (Lander with `MemLocker` and a GitHub fake)

### S43-6: Restarts and lock backends (what is knowable)
- **Given** the queue lives in the memory of the factoryd that runs the worker
- **When** factoryd restarts, or several factoryd share a Postgres advisory lock (`PGLocker`)
- **Then** the view reports `scope:"process"`: it lists only this process's holder and waiters. After a restart the list is empty until Temporal retries the in-flight Land activities, which re-enter the queue with a new arrival time (wait restarts from zero; the Postgres lock itself is freed by the dropped connection). With `PGLocker` the queue is not FIFO (it polls), so `position` is arrival order in this process, advisory only. A slot held by another process is invisible. With `MemLocker` (single worker) the view is complete
- **Test level:** unit (a fresh tracker is empty; `scope` is `process`). `make test-pg` is not affected: no Postgres code changes

### S43-7: History comes from the existing metrics
- **Given** the `Lander` already emits `factory.lander.slot_wait` and `factory.lander.land_duration`
- **When** `GET /v1/queue`
- **Then** the response carries no computed percentiles or averages, only `metrics` pointing at those Prometheus series on `/metrics`; the `Observe` callback and `Metrics` struct are unchanged
- **Test level:** unit (API decodes `metrics`, response has no other duration aggregates) + existing lander metrics tests

### S43-8: Read-only
- **Given** the API
- **When** POST, PUT, PATCH or DELETE is sent to `/v1/queue`
- **Then** 405, and the queue is unchanged; the `queueview.Reader` interface has no mutating method
- **Test level:** unit (API)

### S43-9: Bounded output and bad input
- **Given** more than `MaxWaiting` (100) waiters on one repo, or more than `MaxRepos` (50) repos queued
- **When** `GET /v1/queue`
- **Then** `waiting` holds at most 100 entries with `truncated:true` and the real `waiting_total`; at most 50 repos with top-level `truncated:true`; a malformed `repo` (not `owner/name`) gets 400; an unavailable tracker gives `available:false`
- **Test level:** unit (tracker + API)

## Non-functional
- One mutex-guarded in-memory map; a snapshot copies at most 100 waiters per repo and 50 repos. No store, Temporal or
  GitHub calls on the read path.
- Exposes only Work Order IDs, PR numbers and timings already visible on `GET /v1/workorders` (ADR-0015 rule 3).
- Tracking never changes landing: `Enter/Acquired/Leave` run around the existing `acquire`; invariant 6 is untouched
  (`workflow.go` is not edited).

## Open questions
None. Decision taken: the API and worker may run in different factoryd processes; the view then reports
`available:false` rather than guessing. A cross-process view (a Postgres queue table) can be added later if the
Console needs it; it would be a new spec.
