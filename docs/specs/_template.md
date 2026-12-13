# Spec <issue>: <feature name>

| Field | Value |
|---|---|
| Issue | #<issue> |
| Pillar / ADR | P<nn> / ADR-<nnnn> |
| Status | Draft / Approved / Implemented |

## Problem
One paragraph: who needs what, and why. Link the pillar or ADR that asks for it.

## Scope
- **In:** what this change delivers.
- **Out:** what it explicitly does not do (and which issue will).

## Contract
The interfaces this feature adds or changes: endpoints with request and response shapes and status codes, Go and
Python signatures, CLI flags, config, metrics names, and Work Order fields (a field change follows invariant 1).

## Scenarios
Each scenario is one use case the system must support. IDs are stable: never renumber, only append. Each scenario
needs at least one test that carries `// spec: S<issue>-<n>` (Go) or `# spec: S<issue>-<n>` (Python) and asserts
its Then clause.

Cover the happy path, every error or edge case named in the contract, and the end-to-end flow through the factory
(Work Order → … → terminal status) when the feature is on that path.

### S<issue>-1: <happy path, short name>
- **Given** <starting state>
- **When** <action>
- **Then** <observable outcome>
- **Test level:** unit / integration (Postgres, flagd) / e2e (Temporal) / compose-demo

### S<issue>-2: <error or edge case>
- **Given** …
- **When** …
- **Then** …
- **Test level:** …

## Non-functional
Limits and bounds (rows, time, memory), security and redaction rules (ADR-0015 rule 3, P08), telemetry, and
behaviour when a dependency is unavailable.

## Open questions
Anything that needs an owner decision. A spec with open questions isn't Approved, and implementation doesn't
start until they're answered.
