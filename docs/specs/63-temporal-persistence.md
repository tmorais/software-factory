# Spec 63: Durable local Temporal history

| Field | Value |
|---|---|
| Issue | #63 |
| Pillar / ADR | P03 / ADR-0007, ADR-0014, ADR-0020, ADR-0025 |
| Status | Implemented |

## Problem
The in-memory server loses active runs on restart, including the 72-hour human gate in #49 row 4.

## Scope
Use the local Temporal CLI's file-backed SQLite mode as the durable alternative allowed by #63.
Keep Work Orders and audit in Postgres. Exclude production, host loss, volume deletion and cutover.

## Contract
Ordinary Compose down/up preserves workflow IDs, run IDs, history and pending timers.
No API or Work Order changes. Existing in-memory histories cannot migrate.

## Scenarios

### S63-1: Recover an open gate
- **Given** a real Temporal run with fake adapters awaiting approval and its 72-hour timer scheduled
- **When** the worker stops and Compose removes and recreates Temporal with the same volume
- **Then** the same run still awaits approval and lands after a simulated approval
- **Test level:** Compose e2e

### S63-2: Keep persistence private
- **Given** the local Compose profile
- **When** Temporal stores history
- **Then** only Temporal mounts its named volume and its networks remain default and internal control
- **Test level:** unit

## Non-functional
The recovery test uses disposable project storage and dynamic loopback ports. No inference or live repository.

## Open questions
None.
