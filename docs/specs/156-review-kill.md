# Spec 156: Expose self-hosting kill state for independent review

| Field | Value |
|---|---|
| Issue | [#156](https://github.com/tmorais/software-factory/issues/156) |
| Pillar / ADR | P09 / ADR-0025, ADR-0012; child of #112 (`docs/specs/112-factory-proof.md`, S112-3) |
| Status | Approved |

## Problem
The independent reviewer must see the effective kill state before it submits a decision (S112-4). `GET /v1/system`
shows the global and per-class kill rows but not the self-hosting flag (`factory-kill-self-hosting`) that halts Work
Orders whose target is the factory's own repo (spec 71). Without it a reviewer cannot tell a self-target run is halted.

## Scope
- **In:** a separate `self_hosting_kill` object on `GET /v1/system`, evaluated through `killswitch.TargetChecker.KilledForRepo`
  for the configured self repo (`FACTORY_SELF_REPO`, default `killswitch.DefaultSelfRepo`).
- **Out:** policy, workflow or decision-endpoint changes (#158); self-target runs; changes to `kill_switch` rows.

## Contract
`GET /v1/system` gains `self_hosting_kill: {"killed": bool, "error"?: string}`, always present.
- `Server.SelfRepo` (string, optional) names the repo; empty means `killswitch.DefaultSelfRepo`. `factoryd` sets it from `FACTORY_SELF_REPO`.
- Fail closed (invariant 3): a missing `Kill`, a `Kill` that is not a `killswitch.TargetChecker`, or an evaluation error reports `killed: true`.
- An evaluation error sets `error` to the fixed text `flag unreadable`; provider error text is never exposed.
- `kill_switch` rows (ordering, global/class evaluation) and `components` are unchanged.

## Scenarios

### S156-1: Report the self-hosting flag for the configured repo
- **Given** a checker whose self-hosting flag is off or on, and a configured or default self repo
- **When** GET /v1/system is requested
- **Then** `self_hosting_kill.killed` mirrors `KilledForRepo` for that repo (default repo when unset, overridden repo when set), with no `error`, and `kill_switch` rows keep their sorted class order and global/class results.
- **Test level:** unit

### S156-2: Missing or unreadable means killed
- **Given** no checker, a checker without `KilledForRepo`, or a checker whose evaluation fails with a provider error
- **When** GET /v1/system is requested
- **Then** `self_hosting_kill.killed` is true; on evaluation error `error` is `flag unreadable` and the body contains no provider error text.
- **Test level:** unit

## Non-functional
No new dependencies, no workflow or policy edits. Reads only; no extra network calls beyond the existing flag evaluation.
