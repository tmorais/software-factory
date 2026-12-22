# Spec 223: Keep the Console kill state fail-closed and fresh

| Field | Value |
|---|---|
| Issue | [#223](https://github.com/tmorais/software-factory/issues/223) |
| Pillar / ADR | P09 / ADR-0025; extends spec 218, supports the #116 kill drill |
| Status | Implemented |

## Problem
The System view decoded a per-class kill row as killed only for `killed: true`, so a missing or malformed value read
"active". The view also never refreshed while open, so "active" could stay on screen after a switch was flipped.

## Scope
- **In:** fail-closed decoding and display of `kill_switch` rows; refreshing the System view; showing a failed refresh.
- **Out:** API, policy, workflow and dependency changes.

## Contract
No endpoint change. A class row and `self_hosting_kill` follow one rule (spec 218): **active** only for a boolean
`killed: false` with no `error` key. Everything else shows as **killed**, and an unknown value says "State unknown".

While open, the System view refreshes every **30 s** (as Overview does), and on the event stream's reconnect and
polling-fallback signals. Per-Work-Order events do not trigger it. A `/v1/system` request is abandoned after 4.5 s,
so a hung API counts as a failed refresh.

After a failed refresh no flag reads "active": every flag reads killed with "State unknown: could not be refreshed",
and an alert says the page may be out of date. The next successful refresh restores it.

## Scenarios

### S223-1: Class row decoding
- **Given** a class row whose `killed` is missing or not a boolean, or that has an `error` key
- **When** the response is decoded and rendered
- **Then** it reads "killed" with "State unknown"; only `killed: false` without `error` reads "active".
- **Test level:** unit

### S223-2: View input
- **Given** the same bad values passed straight to the view
- **When** it renders
- **Then** they read "killed" with a text reason.
- **Test level:** unit

### S223-3: Malformed rows are kept
- **Given** a row that is not an object, or has no `killed`
- **When** the response is decoded
- **Then** the row is shown as unknown, not dropped.
- **Test level:** unit

### S223-4: Refresh while open
- **Given** the System view is open
- **When** 30 s pass, or the stream signals "all"
- **Then** the view fetches `/v1/system` again.
- **Test level:** unit (wiring)

### S223-5: Quiet background refresh
- **Given** a refresh
- **When** the view is patched
- **Then** only the live region is replaced, the heading keeps its place, and nothing in unchanged content is a live
  region that would announce it again.
- **Test level:** unit

### S223-6: Failed refresh
- **Given** flags shown as active
- **When** a refresh fails
- **Then** they read killed and unknown and an alert is shown, once until a refresh succeeds.
- **Test level:** unit

### S223-7: Hung request
- **Given** `/v1/system` does not answer
- **When** 4.5 s pass
- **Then** the request is aborted and reported as failed.
- **Test level:** unit
