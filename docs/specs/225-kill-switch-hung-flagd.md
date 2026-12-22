# Spec 225: kill switch fails closed when flagd hangs

| Field | Value |
|---|---|
| Issue | #225 |
| Pillar / ADR | P09 / ADR-0012, ADR-0025 |
| Status | Implemented |

## Problem
With flagd paused (TCP open, no answers), every kill check kept returning "not killed" for as long as measured
(720 s), a flag turned on was not seen, and the flagd health row stayed ok. The flagd provider caches static flags
and serves them without contacting flagd, so the fail-closed default never applied (invariant 3).

## Scope
- **In:** uncached flag reads, a time limit per kill check, a prompt `/v1/system` while flagd hangs, recovery
  without restarting `factoryd`.
- **Out:** flag definitions, policies, workflow steps and order, HTTP/2 keepalive settings, caching of any kind.

## Contract
- `flagdprovider.New(host string, port uint16)` (`internal/killswitch/flagdprovider`): the only way `factoryd` builds its provider. RPC
  resolver, cache off; `FLAGD_CACHE` and `FLAGD_RESOLVER` cannot turn either back.
- `OpenFeatureChecker.Killed` and `KilledForRepo` each return within 1 s (`checkTimeout`), or sooner if the
  caller's context ends. No answer in time, a cancelled or expired context, or any evaluation error returns
  `killed=true` with a non-nil error. The bound holds even if the provider ignores the context.
- The provider's own unary deadline (500 ms, `FLAGD_DEADLINE_MS`) usually fires first; the 1 s limit is ours.
- `/v1/system`: same response shape, row order and fixed error strings (spec 156). Flags, the Temporal health check and the probes are read concurrently.

## Scenarios

### S225-1: hung flagd after a good read
- **Given** a flag was read successfully and flagd then stops answering with its connections open
- **When** the same checker reads again
- **Then** it returns killed with an error within 1.5 s, for class and self-hosting checks
- **Test level:** unit (fake flagd over h2c) and a real flagd container, paused

### S225-2: flag turned on
- **Given** a flag was read as off
- **When** flagd now serves it as on
- **Then** the next check returns killed
- **Test level:** unit

### S225-3: stopped flagd
- **Given** a flag was read successfully and flagd then closes its listener and connections
- **When** the checker reads again, with no grace period
- **Then** it returns killed
- **Test level:** unit

### S225-4: recovery
- **Given** checks report killed because flagd hangs or is stopped
- **When** flagd answers again
- **Then** the same process reports not killed, without a new provider
- **Test level:** unit

### S225-5: flagd hung at startup
- **Given** flagd accepts connections but never answers when the provider is initialised
- **When** a check runs, and later flagd answers
- **Then** it is killed while hung and recovers afterwards without restart
- **Test level:** unit

### S225-6: hard time limit and caller cancellation
- **Given** a provider that ignores the context and never returns, or returns "off" to a cancelled caller
- **When** a check runs
- **Then** it returns killed with an error, within the limit
- **Test level:** unit

### S225-7: `/v1/system` while flagd hangs
- **Given** flagd hangs after a good read, and Temporal and a probe hang too
- **When** `GET /v1/system`
- **Then** it answers in under 4 s, components stay in the order flagd, temporal, probes, every class and self-hosting row is killed, flagd is not ok, rows are sorted
  and no provider error text appears
- **Test level:** unit (HTTP handler over the fake flagd)

## Non-functional
- Every check is one flagd round trip per flag (global, class; one more for the self repo).
- A flagd answer slower than the limit halts the Work Order. This is intended: invariant 3 prefers a false stop.
- A provider that ignores its context leaves one goroutine per abandoned check until it returns.
- No new dependencies; provider error text stays out of responses (ADR-0015 rule 3).

## Open questions
None.
