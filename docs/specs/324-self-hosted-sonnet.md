# Spec 324: Use Sonnet 5.6 for self-hosted orders

| Field | Value |
|---|---|
| Issue | #324 |
| Pillar / ADR | P13, P12 / ADR-0025, ADR-0031 |
| Status | Draft |

## Scope and contract

Pin the self-hosting runtime to the model evaluated in #251. Planning stays outside the run. Preserve the Work Order schema, budget ceilings, human gate, kill switches and hybrid policy. The local agent invocation carries the remaining allowance for self work. Existing orders on queue v2 need their v2 poller until drained.

## Scenarios

### S324-1: Check the runtime before spending
- **Given** a local self-hosting order
- **When** admitting it and again before execution
- **Then** require Anthropic `claude-sonnet-5-6` at `http://model-gateway:8088` on the v3 worker. Reject drift without fallback or an invocation (S159-1).
- **Test level:** Go admission and HTTP adapter tests

### S324-2: Limit each self-hosted run
- **Given** a self-hosted implementer with earlier spend deducted
- **When** it reaches the allowance, 50 calls, three failed verifications or 25 minutes
- **Then** stop before another call and report spend. Only a non-budget stop with an unchanged verified tree can deliver work (S159-2 through S159-4).
- **Test level:** scripted model and Go adapter tests

### S324-3: Account for failed attempts
- **Given** a self-hosted agent or Auto-Fix failure
- **When** complete usage is unavailable
- **Then** reserve the remaining budget or higher reported spend and halt for reconciliation. Preserve known-cost retries, kill handling and historical replay (S159-5).
- **Test level:** Temporal workflow tests

### S324-4: Preserve ordinary and evaluation behavior
- **Given** ordinary orders including local Ollama or a golden-task evaluation
- **When** the implementer runs
- **Then** keep ordinary post-run budget accounting, existing retry estimates and the evaluation harness's own budget and timeout checks. Do not apply the self-hosting stops.
- **Test level:** Go workflow and HTTP tests, scripted Python model tests

### S324-5: Authenticate gateway requests
- **Given** the isolated agent and model gateway
- **When** invoking the pinned provider
- **Then** require the stack token at the gateway, keep the provider key there and keep invocation credentials out of verification commands (S298-16 and S298-17).
- **Test level:** Python unit and Compose isolation tests with synthetic credentials

### S324-6: Carry complete usage or a lower bound across the invocation boundary
- **Given** a self-hosted agent or Auto-Fix run with zero or more metered turns
- **When** a stream ends without complete final usage, including on failure
- **Then** report HTTP 500 with `cost_lower_bound_usd` for metered turns instead of a final `cost_usd`. Start no further model call. Apply S324-3 once, recording both the lower bound and the reservation in the failed-attempt audit. A failure before any stream starts or after all usage is complete retains its known cost.
- **Test level:** scripted Strands streams over loopback HTTP, Go adapter tests for both operations and Temporal workflow tests
