# Spec 104: Watch demo orders in Console v1

| Field | Value |
|---|---|
| Issue | #104 |
| Pillar / ADR | P10 / ADR-0015, ADR-0023 |
| Status | Implemented |

## Problem
After submitting demo orders, operators follow the Watch link to the embedded v0 pages even though
the private stack starts the standalone Console described in [ADR-0023](../blueprint/decisions/ADR-0023-console-v1-stack.md).

## Scope
- **In:** The Watch link in the successful submission summary.
- **Out:** Routing, stack isolation, order submission and availability of v0.

## Contract
The summary prints `Watch http://127.0.0.1:18088/ (read-only).` independently of the API URL.

## Scenarios
### S104-1: Watch submitted orders
- **Given** a private demo stack with a separate API endpoint
- **When** `make demo-console` successfully submits orders
- **Then** the Watch link points to the read-only v1 Console at `http://127.0.0.1:18088/`.
- **Test level:** unit (script with fake API)

## Non-functional
The Console link stays on loopback. Printing it requires no additional network calls.

## Open questions
None.
