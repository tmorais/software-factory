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
- `api.Server` gains an optional `StartedAt time.Time`. `cmd/factoryd` sets it once from the clock at startup.
- `api.System` gains `started_at`, an RFC 3339 timestamp in UTC. It is omitted when `StartedAt` is the zero time.
- No other field, route or status code changes.

## Scenarios

### S325-1: Start time is reported
- **Given** a Server whose StartedAt is a known time in a non-UTC zone
- **When** GET /v1/system is requested
- **Then** the response is 200 and started_at is the same instant in UTC
- **Test level:** unit

### S325-2: Start time does not move
- **Given** a Server with a StartedAt and a clock that advances between requests
- **When** GET /v1/system is requested twice
- **Then** started_at is identical in both responses while checked_at advances
- **Test level:** unit

### S325-3: Unknown start time is absent
- **Given** a Server without a StartedAt
- **When** GET /v1/system is requested
- **Then** the response is 200 and has no started_at key
- **Test level:** unit

## Non-functional
Read-only and constant cost: no storage, no extra probe, no model call. The value is a timestamp only, with no host,
path, version or configuration detail.

## Open questions
None.
