# Spec 66: Failed agent attempts count toward the budget

| Field | Value |
|---|---|
| Issue | #66 (sub-issue of #49, exit row 5b) |
| Pillar / ADR | P12 (invariant 4), ADR-0024 |
| Status | Approved |

## Problem
Invariant 4 says the budget is enforced after every token-spending step. Today the workflow charges only the
`CostUSD` of a *successful* agent or Auto-Fix result. An attempt that spends tokens and then fails (agent error,
`budget-exceeded`, no changes, push failure, timeout) returns an error with no cost, and Temporal retries it, so a
Work Order can spend several times its `max_usd` without the workflow ever seeing it. Self-hosting (#49, row 5b)
needs this closed before the factory builds its own code.

## Scope
- **In:** carry the spend of a failed attempt from the adapter and the Python agent to the workflow; charge every
  attempt once; halt on exhaustion; audit each attempt; state the policy for an unknown spend.
- **Out:** the price table (P12 gateway), a monthly cap, and per-token metering of CI. Lander and risk steps spend
  no tokens.

## Contract
- `playbook.WithAttemptCost(err, costUSD, known)`: attaches `AttemptCost{CostUSD, Known}` as Temporal application
  error details. The error type and non-retryable flag are preserved.
- `agenthttp.Runner` wraps every `Run`/`AutoFix` failure with it. Failure before the agent is called: known `$0`.
  Agent 4xx: known `$0`. Agent response carrying `cost_usd` (including 5xx and non-`completed` status), `NoChanges`,
  push or PR failure: known, that cost. No response (timeout, transport error, crash) or a 5xx without `cost_usd`:
  unknown.
- Python: `kit.http_runtime.ChargedFailure(message, cost_usd)` makes the 500 body carry `cost_usd`;
  `kit.budget.partial_cost(agent, guard)` reads a failed Strands run's usage and never raises.
- Workflow (version `failed-attempt-budget`): agent and Auto-Fix activities run with no activity-level retry; the
  workflow retries retryable failures itself, at most 2 attempts per step (as before), and charges every attempt.
  Attempt id: `agent#<n>`, `autofix-<k>#<n>`.
- Audit: new event `agent.attempt.failed` with `attempt_id`, `cost_usd`, `cost_known`, `error`, and `cost_reason` when
  unknown. `autofix.pushed` gains `cost_usd`. No Work Order field changes (invariant 1 not touched).
- **Unknown-spend policy:** Self-hosting follows S159-5. For other targets charge a conservative estimate of 25% of `policy.budget.max_usd` per unknown attempt,
  recorded with `cost_known=false` and a reason. It is a constant in `workflow.go`, not a Work Order field. Two unknown
  attempts therefore use half the budget, and the Work Order halts when the estimate pushes spend over the cap.
- Before a retry the kill switch is checked again (invariant 3).
- Runs started before this version replay the old behaviour (`workflow.GetVersion`, invariant 6).

## Scenarios

### S66-1: A successful attempt charges as today
- **Given** an agent that succeeds with cost $5 and a cap of $40
- **When** the Work Order runs, including one Auto-Fix
- **Then** `SpentUSD` is the sum of the two results, no `agent.attempt.failed` event exists, and `autofix.pushed`
  carries its `cost_usd`
- **Test level:** e2e (Temporal testsuite)

### S66-2: A failed attempt that spent tokens is still charged
- **Given** the agent's first call fails with a known cost of $3 and the second succeeds with $5
- **When** the Work Order runs
- **Then** `SpentUSD` is $8 and the Work Order lands
- **Test level:** e2e (Temporal testsuite)

### S66-3: The runner reports the spend on every failure path
- **Given** the HTTP runner and an agent that fails in one of these ways: 5xx with `cost_usd`; 200 with status
  `budget-exceeded` and cost; completed with no changes; push failure; 4xx; failure before the call
- **When** `Run` (and `AutoFix`) fail
- **Then** the error carries `AttemptCost` with the agent's cost and `Known=true` (4xx and pre-call: `$0`), and the
  error type and non-retryable flag are unchanged
- **Test level:** unit

### S66-4: A retry does not double-charge
- **Given** a retryable failure with known cost $2, then a success of $5
- **When** the workflow retries
- **Then** exactly one `agent.attempt.failed` event exists with `attempt_id=agent#1`, the success is charged once, and
  `SpentUSD` is $7. A non-retryable failure with cost is charged once and not retried
- **Test level:** e2e (Temporal testsuite)

### S66-5: Exhaustion caused by failed attempts halts the Work Order
- **Given** a cap of $4 and an agent whose first attempt fails with known cost $5
- **When** the failure is charged
- **Then** the Work Order ends `halted` with reason `budget exceeded: spent $5.00 of $4.00`, the agent is not
  retried, and the audit trail has `agent.attempt.failed` then `workorder.halted`
- **Test level:** e2e (Temporal testsuite)

### S66-6: Spend is visible per attempt
- **Given** a run with a failed Auto-Fix attempt followed by a successful one
- **When** the audit trail is read
- **Then** it lists `agent.attempt.failed` (`attempt_id=autofix-1#1`, `cost_usd`, `cost_known=true`) and
  `autofix.pushed` (`cost_usd`) in order
- **Test level:** e2e (Temporal testsuite)

### S66-7: An unreported spend is charged as an estimate
- **Given** a non-self attempt that fails without a reported cost (timeout, crash, transport error, or unreadable usage in
  the agent)
- **When** the workflow charges it
- **Then** it adds 25% of `max_usd`, the audit event has `cost_known=false` and `cost_reason`, and the estimate
  accumulates with other spend toward the cap (the Work Order halts when the total exceeds it). Python: an unreadable usage raises the original error, with no cost
- **Test level:** e2e (Temporal testsuite), unit (Python)

### S66-8: The agent reports the spend of a run that fails
- **Given** a Strands run that raises after consuming tokens
- **When** the handler fails
- **Then** `ChargedFailure.cost_usd` equals the priced usage and the HTTP 500 body carries `cost_usd`
- **Test level:** unit (Python)

### S66-9: A retry re-checks the kill switch
- **Given** a retryable failure and a kill switch that turns on after the first attempt
- **When** the workflow would retry
- **Then** the Work Order ends `halted` before the retry, with the failed attempt already charged
- **Test level:** e2e (Temporal testsuite)

## Non-functional
- Audit `error` attribute is truncated to 500 characters; error text from the agent is not logged beyond that.
- If the audit sink is down the workflow blocks, as for every other audit event (P09).

## Open questions
None. The unknown-spend estimate (25%) is a proposal the owner can retune; it is one constant.
