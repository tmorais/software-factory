# Spec 73: Isolate local telemetry services

| Field | Value |
|---|---|
| Issue | #73 |
| Pillar / ADR | P08 / ADR-0020, ADR-0019 |
| Status | Implemented |

## Problem
With the optional telemetry profile active, publishing Jaeger and Collector ports directly gave both
services outbound connectivity. ADR-0020 requires isolation even when developers view traces on the host.

## Scope
- **In:** isolate both telemetry services, keep local OTLP, metrics and Jaeger endpoints available through an existing relay image.
- **Out:** changing the proxy allow-lists or the live egress suite (issue #60).

## Contract
The optional `otel` profile uses `host-edge-otel` to relay IPv4 loopback TCP ports 4317, 4318 and 8889 to
`otel-collector` and 16686 to `jaeger`. Callers inside Compose continue using internal service names.

## Scenarios
### S73-1: Telemetry workloads have no direct route out
- **Given** the otel profile is enabled
- **When** Compose configures Jaeger and the Collector
- **Then** both use only internal networks and neither publishes any port
- **Test level:** unit

### S73-2: Existing telemetry paths stay internal
- **Given** factoryd and the agent export telemetry
- **When** containers resolve their peers
- **Then** factoryd and the agent share an internal network with the Collector, the Collector and factoryd share one with Jaeger, and the agent and CI runner have no network shared with Jaeger
- **Test level:** unit

### S73-3: Loopback clients can reach the four existing endpoints
- **Given** local clients use the original ports
- **When** the otel profile starts
- **Then** the profile-specific relay publishes exactly the four loopback bindings and forwards each to its designated internal target
- **Test level:** unit and Compose smoke test

## Non-functional
Reuse the existing non-root relay image with a read-only filesystem, dropped capabilities and no new privileges.
No AWS credentials or model access are needed.

## Open questions
None.
