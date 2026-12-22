# Spec 228: kill switch survives a panicking flag provider

| Field | Value |
|---|---|
| Issue | #228 |
| Pillar / ADR | P09 / ADR-0012 |
| Status | Implemented |

## Problem
`OpenFeatureChecker` evaluates each flag in its own goroutine (spec 225) and the OpenFeature SDK does not recover
panics during evaluation. A panic in the provider therefore ends the whole `factoryd` process.

## Scope
- **In:** recover a panic in that goroutine and report the check as killed with an error (invariant 3).
- **Out:** panics in goroutines the provider starts itself; connections piling up while flagd hangs (#229).

## Contract
- `Killed` and `KilledForRepo` return `killed=true`, a non-nil error and the usual
  `flag <key> unreadable (fail-closed)` reason when the provider panics.
- The panic value is dropped: it is not in the reason, the error, `/v1/system` or the log. The log records the
  flag key and the stack.
- Time limit, cancellation and no caching are unchanged (spec 225).

## Scenarios

### S228-1: provider panics
- **Given** a provider that panics on the global flag, or on the class or self-hosting flag
- **When** `Killed` or `KilledForRepo` runs
- **Then** it returns killed with an error, and the panic value is in neither the reason nor the error
- **Test level:** unit

### S228-2: panic after the time limit
- **Given** a check that already returned killed because the provider did not answer in time
- **When** the abandoned evaluation then panics
- **Then** the process survives
- **Test level:** unit

### S228-3: `/v1/system` with a panicking provider
- **Given** a provider that panics
- **When** `GET /v1/system`
- **Then** every class and self-hosting row is killed with the error `flag unreadable`, and the panic value is absent
- **Test level:** unit (HTTP handler)

## Non-functional
No new dependencies.

## Open questions
None.
