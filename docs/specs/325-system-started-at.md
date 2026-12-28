# Spec 325: system status reports when factoryd started

| Field | Value |
|---|---|
| Issue | #325 |
| Pillar / ADR | P13 / ADR-0015 |
| Status | Approved |

## Problem
After a restart or a rebuild, an operator cannot tell from the Factory API whether the running factoryd is the new
process. `GET /v1/system` reports health at the time of the request, but not when the process started (P13, ADR-0015).

## Scope
- **In:** a `started_at` field on `GET /v1/system`, set once by factoryd at startup.
- **Out:** build version or commit, uptime as a duration, a Console view of the field, metrics.

## Contract
- `api.Server` gains an optional `StartedAt time.Time`. `cmd/factoryd` captures the clock once, at startup, and sets it on the Server through a small function that a unit test in `cmd/factoryd` can call.
- `api.System` gains `started_at` with the JSON option `omitzero`: an RFC 3339 timestamp in UTC, omitted when `StartedAt` is the zero time. `checked_at` keeps using the wall clock.
- No other field, route or status code changes.

## Scenarios

### S325-1: Start time is reported
- **Given** a Server whose StartedAt is a known time in a non-UTC zone
- **When** GET /v1/system is requested
- **Then** the response is 200 and started_at is the same instant in UTC
- **Test level:** unit

### S325-2: Start time does not move
- **Given** a Server with a StartedAt, and time passing between two requests
- **When** GET /v1/system is requested twice
- **Then** started_at is identical in both responses while checked_at is later in the second
- **Test level:** unit

### S325-3: Unknown start time is absent
- **Given** a Server without a StartedAt
- **When** GET /v1/system is requested
- **Then** the response is 200 and has no started_at key
- **Test level:** unit

### S325-4: factoryd sets the start time
- **Given** the function in cmd/factoryd that sets the start time on the API server
- **When** it is called with a known startup time
- **Then** GET /v1/system on that server reports started_at equal to that time, and factoryd's main uses the same function
- **Test level:** unit

## Non-functional
Read-only and constant cost: no storage, no extra probe, no model call. The value is a timestamp only, with no host,
path, version or configuration detail.

## Open questions
None.
