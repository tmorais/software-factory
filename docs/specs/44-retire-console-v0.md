# Spec 44: Retire embedded Factory Console pages

| Field | Value |
|---|---|
| Issue | #44 |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0024 |
| Status | Implemented |

## Problem
[Parity proof for #96](../proofs/pr-145/PROOF.md) confirms the standalone Console covers the embedded views. Maintaining both duplicates presentation logic.

## Scope
Remove factoryd HTML, redirects and assets. Point local users to the standalone Console. Grafana panels are optional and deferred.

## Contract
Old Console URLs return 404. The read-only web app continues to consume the existing JSON and event APIs. Metrics stay on factoryd.

## Scenarios

### S44-1: Retired routes
- **Given** factoryd with a stored Work Order
- **When** clients request the old list, detail, system or CSS paths
- **Then** factoryd returns 404 without redirecting or serving HTML, including for a landed order.
- **Test level:** unit and Temporal e2e

### S44-2: Standalone reads
- **Given** a configured API with a stored Work Order
- **When** the Console reads detail, timeline and system data and Prometheus scrapes metrics
- **Then** diagnostic links and run state remain available, sensitive timeline attributes stay redacted and metrics respond successfully.
- **Test level:** unit

## Non-functional
Keep the existing loopback bindings, read-only proxy and live updates.

## Open questions
None.
