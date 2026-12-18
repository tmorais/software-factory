# Spec 96 Console parity

| Field | Value |
|---|---|
| Issue | #96 |
| Pillar / ADR | P10 / ADR-0015, ADR-0023 |
| Status | Implemented |

## Problem
Operators need the same diagnostic context in both consoles before #44.

## Scope
Compare the same seeded records through both views. Keep v0, deployment and demos unchanged.

## Contract
GET /v1/system adds checked_at (UTC at probe completion) and optional temporal_ui.
GET /v1/workorders/{id} adds optional temporal_url and jaeger_url for local diagnostics.
No Work Order schema changes.

## Scenarios
### S96-1
Given a saved order with a different live status, when viewing fleet and detail,
then show budget, both statuses, tenant and budget tier. Show forbidden path count
and verification presence without disclosing paths or command text. Unit tests.

### S96-2
Given local diagnostics, when opening detail or System, then show configured
loopback links and server check time. Omit unsupported destinations and absent fields.
Go and console unit tests.

### S96-3
Given a disconnected stream or failed request, when navigating by keyboard on a narrow
screen, then retain stale data with a warning or offer Retry and recover when available.
Browser acceptance and live channel unit tests.

## Non-functional
Measure navigation through rendered fleet at 1,000 seeded orders on loopback.
Nearest-rank p95 must be under 500 ms. Exclude prompts, arguments and file contents.

## Open questions
None.
