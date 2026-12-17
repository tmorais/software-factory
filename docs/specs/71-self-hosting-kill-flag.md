# Spec 71: factory-kill-self-hosting flag

| Field | Value |
|---|---|
| Issue | #71 (sub-issue of #49) |
| Pillar / ADR | P08 / ADR-0012 |
| Status | Approved |

## Problem
Spec 49 section 5 proposes a kill switch for self-hosted runs only, so the owner can stop the factory changing its own
code while it keeps working on other repos. The global and per-class flags cannot do that. Invariant 3 requires that
the switch fails closed and is checked before every world-changing step.

## Scope
- **In:** flag `factory-kill-self-hosting` in `deploy/flags/`; a per-target check in `internal/killswitch`; a check in
  the playbook before the agent, Auto-Fix and land steps; the self repo is configurable and compared case-insensitively.
  Hybrid initial and Auto-Fix attempts recheck before planning, implementation, verification, review and push.
- **Out:** the Lander's own pre-merge check (it keeps the class and global check; the workflow check before land
  gates the merge), the reviewer reading kill state (spec 49), the compiler refusing self-hosted Work Orders.

## Contract
- `killswitch.SelfHostingFlag = "factory-kill-self-hosting"`; `killswitch.DefaultSelfRepo = "tmorais/software-factory"`.
- `killswitch.TargetChecker`: `KilledForRepo(ctx, repo) (killed bool, reason string, err error)`, implemented by
  `OpenFeatureChecker` and `Static`. `OpenFeatureChecker.WithSelfRepo(repo)` overrides the default; `factoryd` reads
  `FACTORY_SELF_REPO` (empty keeps the default).
- Activity `CheckSelfHostingKill(repo)`, called from `run.killed` after the global and class check, behind
  `workflow.GetVersion("selfhost-kill-flag")` so running workflows replay unchanged.
- `deploy/flags/factory-flags.flagd.json`: flag defined, `ENABLED`, default variant `off`.

## Scenarios

### S71-1: The flag halts a self-targeted Work Order before every world-changing step
- **Given** the flag is on and a Work Order has `target.repo` equal to the self repo ignoring case
- **When** the playbook reaches the agent, Auto-Fix or land check
- **Then** the Work Order ends `halted`, the reason names the step and the flag, and the audit trail has `workorder.halted`
- **Test level:** unit and Temporal workflow test

### S71-2: Other repos are unaffected
- **Given** the flag is on and a Work Order targets another repo
- **When** it runs
- **Then** it is not halted by this flag and lands as usual
- **Test level:** unit and Temporal workflow test

### S71-3: Unreadable or missing flag fails closed for self-targeted Work Orders
- **Given** flagd is unreachable or the flag is missing
- **When** the self-hosting check runs for the self repo
- **Then** the result is killed with an error reason; for other repos the flag is not read
- **Test level:** unit

### S71-4: The global kill switch still wins
- **Given** the global flag and the self-hosting flag are both on
- **When** a self-targeted Work Order runs
- **Then** it halts and the reason names the global flag
- **Test level:** Temporal workflow test

### S71-5: The flag is off by default and defined in deploy/flags
- **Given** the shipped flagd definitions
- **When** the flag is read with no override
- **Then** it exists, is `ENABLED` and defaults to `off`, so self-targeted Work Orders run
- **Test level:** unit and Temporal workflow test

### S71-6: Toggling mid-run halts at the next check
- **Given** a self-targeted Work Order is running with the flag off
- **When** the flag is turned on
- **Then** the Work Order halts before the next Auto-Fix or land step
- **Test level:** Temporal workflow test

### S71-7: Hybrid attempts honor mid-attempt changes
- **Given** a hybrid initial or Auto-Fix attempt targeting the self repo
- **When** the flag turns on or becomes unreadable before any stage
- **Then** stop before that stage, preserve costs already incurred and never push the change
- **Test level:** agent runner unit tests

## Non-functional
Workflow checks use short activities, and hybrid checks run inside the agent activity; no flagd call from workflow code. `deploy/flags/` is in spec 49's guardrail set for
factory agents; this change is made by a human-directed session.

## Open questions
None.
