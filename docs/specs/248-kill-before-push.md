# Spec 248: kill switch stops a running agent before it pushes

| Field | Value |
|---|---|
| Issue | #248 |
| Pillar / ADR | P09 / ADR-0012 |
| Status | Approved |

## Problem
The kill switch was checked before the agent and Auto-Fix steps only. In rehearsal W8 the self-hosting flag was turned
on 30 s into an agent step; six minutes later the factory still pushed a branch and opened a PR. The owner said yes, in
the coordinator session on 2026-12-23, to checking before those writes (issue #248 comment).

## Scope
- **In:** a fail-closed check in `agenthttp.Runner` right before every push (`Run`, `AutoFix`, A0 shadow) and again
  right before `EnsurePR`; the workflow ends the order `halted` when that check stops an agent or Auto-Fix step.
- **Out:** aborting a model call already in progress. It may finish, but its result does not leave the machine.
  Also out: flags, their defaults, `deploy/flags/`, timeouts, budgets, the Lander, CI check runs and PR comments.

## Contract
- `agenthttp.Runner.Kill` (`agenthttp.KillSwitch`: `killswitch.Checker` and `TargetChecker`) replaces `Hybrid.Kill`.
  One check serves hybrid stages (S71-7), pushes and `EnsurePR`. It reads the global and class flags, then the
  self-hosting flag for the target repo. `factoryd` passes its configured checker (`FACTORY_SELF_REPO` applies) in
  `http` and `hybrid` modes and refuses to start a real agent without one. A `Runner` with no checker pushes nothing.
- A stopped activity returns the non-retryable application error type `KillSwitch` (as the Lander does), with the
  attempt's spend attached (spec 66). The hybrid stage check used the type `Killed` before.
- Workflow: on `KillSwitch` from an agent or Auto-Fix step, charge and audit the attempt (`agent.attempt.failed`),
  audit `agent.halted` or `auto-fix.halted` (`step`, `flag`), and end `halted` with reason
  `halted during <step>: <flag>`. The kill is the reason even if the charge also exceeds the budget. No retry.
- No `workflow.GetVersion`: the new branch runs only for a `KillSwitch` error from `RunAgent` or `AutoFix`, which
  those activities never returned before, so no earlier history can reach it. Histories with the old `Killed` type
  still end `failed`.

## Limits
- A pushed branch may remain when the flag turns on between the push and the PR. No PR is opened, and the order state
  does not record the branch, because the step returned an error. It is `factory/<work-order-id>`.
- A flag turned on after a check and before the write it guards is not seen until the next check.
- Runs started before `failed-attempt-budget` (spec 66) keep the old path: nothing is pushed, but they end `failed`.

## Scenarios

### S248-1: A flag turned on during the agent run stops the push and the PR
- **Given** the global, class or self-hosting flag is turned on while the agent works (normal or A0 shadow run)
- **When** the agent finishes
- **Then** no branch is pushed, no PR is opened, and the error is `KillSwitch`, names the flag and carries the spend
- **Test level:** unit

### S248-2: A flag turned on between push and PR opens no PR
- **Given** the flag turns on once the branch is on the remote
- **When** the runner reaches `EnsurePR`
- **Then** GitHub receives no PR request and the pushed branch remains
- **Test level:** unit

### S248-3: A blocked Auto-Fix push leaves the branch unchanged
- **Given** a flag is turned on during an Auto-Fix attempt
- **When** the agent finishes
- **Then** the remote branch still points at the previous head
- **Test level:** unit

### S248-4: An unreadable flag or missing checker counts as killed
- **Given** a flag cannot be read, or the runner has no checker
- **When** the runner is about to push
- **Then** nothing is pushed and no PR is opened
- **Test level:** unit

### S248-5: The self-hosting flag affects the configured repo only
- **Given** the self-hosting flag is on
- **When** a Work Order targets another repo, or the configured self repo
- **Then** the former pushes and opens its PR; the latter does neither
- **Test level:** unit

### S248-6: A kill inside an agent step halts the Work Order and charges the attempt
- **Given** the agent or Auto-Fix activity returns `KillSwitch` with its spend
- **When** the workflow handles it
- **Then** the order ends `halted` with the step and flag, the step is not retried, the spend is charged once, and the
  audit trail has `agent.attempt.failed`, `<step>.halted`, `workorder.halted`
- **Test level:** Temporal workflow test

### S248-7: factoryd wires the checker into every real agent
- **Given** agent mode `http` or `hybrid`
- **When** `factoryd` builds the runner
- **Then** it has the checker, and building without one is an error
- **Test level:** unit

### S248-8: Histories recorded before this change replay
- **Given** histories recorded at f1b7e4a where a killed agent or Auto-Fix step ended `failed`
- **When** the new workflow replays them
- **Then** replay succeeds
- **Test level:** e2e (replayer)

## Open questions
None.
