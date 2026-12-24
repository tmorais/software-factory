# Spec 291: Lander slot waiters do not hold pool connections

| Field | Value |
|---|---|
| Issue | #291 |
| Pillar / ADR | P07 / ADR-0004, ADR-0008 |
| Status | Implemented |

## Problem
`lander.PGLocker.Acquire` kept a pool connection while it waited for a repo's slot. The pool has
`max(4, NumCPU)` connections by default, so one landing and three waiters on repo A blocked repo B,
which was idle. That adds merge queue wait across repos (ADR-0004).

## Scope
- **In:** a waiter returns its connection between attempts; only a holder keeps one. A pool filled by
  holders produces an error that names the limit.
- **Out:** arrival order (below), a new flag, changes to the workflow, kill switch or merge logic.

## Contract
`lander.Locker` is unchanged. For `PGLocker`:
- A holder keeps one connection, whose session owns the advisory lock, until release.
- A waiter takes a connection only for one `pg_try_advisory_lock` query.
- If that query fails for any reason, the session is closed, never returned to the pool, because the
  lock may have been granted. An unlock failure closes the session too.
- Each concurrent landing needs one connection in its factoryd process, so a process can land on at
  most `pool_max_conns` repos at once. Raise it in `FACTORY_PG_DSN` (`?pool_max_conns=N`). The store
  and audit pools read the same DSN, so their limit rises too.
- While holders fill the pool, a further landing keeps waiting within the Lander's `SlotTimeout`
  (default 30m). At that deadline the error names the limit and `pool_max_conns`.

### Arrival order: not implemented
Waiters poll, so the order in which they get a slot is not first-come. Ordering across processes
needs a persistent queue, which needs its own crash recovery (stale entries of dead workers must be
detected and removed, or they block the repo). Today the session lock needs no recovery. This stays a
possible follow-up. The queue view (spec 43) already reports `position` as advisory only.

## Scenarios

### S291-1: waiters on one repo do not block another
- **Given** a pool of 4, one holder and three waiters on repo A
- **When** repo B is acquired
- **Then** it succeeds promptly
- **Test level:** integration (Postgres)

### S291-2: a cancelled waiter leaves nothing behind
- **Given** a held slot
- **When** a waiter is cancelled, or cancellation races with getting a free slot
- **Then** the waiter returns, no connection stays acquired and the slot is free for others once any
  granted release has run
- **Test level:** integration (Postgres)

### S291-3: one landing per repo
- **Given** several contenders for one repo on two pools
- **When** they acquire and release repeatedly
- **Then** at most one holds the slot at any time
- **Test level:** integration (Postgres)

### S291-4: a lost holder session frees the slot
- **Given** a holder whose Postgres session is terminated
- **When** another process waits for the repo
- **Then** it gets the slot, and calling the old release is safe
- **Test level:** integration (Postgres)

### S291-5: the pool is full of holders
- **Given** holders on as many repos as the pool has connections
- **When** another acquire reaches its deadline
- **Then** the error names the pool limit and `pool_max_conns`, and `Lander` does not replace it with
  the generic slot timeout
- **Test level:** integration (Postgres)

## Non-functional
One query per waiter per `Poll` (default 1s). No new telemetry or configuration.

## Open questions
None.
