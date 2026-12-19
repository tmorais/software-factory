# Spec 111: Bind landing to the approved head

| Field | Value |
|---|---|
| Issue | #111, implemented by #163 then #164 |
| Pillar / ADR | P09 / [ADR-0025](../blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md) |
| Status | Draft |

## Problem

[Self-hosting](49-self-hosting.md) requires S49-5, S49-9 and S49-13 together.
Today a branch update replaces the verified SHA inside the landing slot, while the
approver stays the same. A pending required check can also outlive a kill check.
A reviewer needs to reconstruct which exact commit was checked, approved and squashed.

## Scope

- **In** — retry safety for the GitHub Lander and strict approval binding for the
  local factory A2 lane defined by ADR-0025. Use fake GitHub, CI, decisions and flags.
- **Out** — changes to decision credentials (#69), general recovery policy (#68),
  Console, charter, protection settings, live pilots, cutover and reviewer proof edits.

## Contract

Keep the Work Order, HTTP and flag contracts. For self-hosted landing, carry
#69's DecisionEvidence in an additive optional LandRequest.Decision
(JSON `decision,omitempty`). Require an affirmative decision by the recorded
approver, valid proof reference and full decision SHA equal to the passed CI
head and request HeadSHA. Missing evidence on a self request fails closed,
including an old activity retry. Derive scope from the target using #69's
canonical comparison, never from the presence of evidence. Preserve other lanes.

Use existing forge.GitHub.MergePR with squash and the exact approved SHA on
every PUT. LandResult.LandedSHA denotes that head, MergeSHA the resulting
commit. Preserve gate.human-decided (by, approve, head_sha, proof_ref) and
landing audit (landed_sha, merge_sha) joined by Work Order ID. Never infer
approval from a successful merge response or replace decision SHA with MergeSHA.

## Scenarios

Each named test carries both the parent and corresponding child spec tags.

### S111-1: Retry the same head (#163, S163-1)

Given X is verified, when required checks return pending then pass, every
merge request pins X. A push to Y before entry causes zero PUTs. A head 409
ends HeadMoved without trying Y. On a lost response, a second Land(X) accepts
only a merged PR still at X with a nonempty squash SHA M, without another PUT.
Different head or missing M fails. Assert request bodies and counts in
TestPinnedMergeRetry using ghFake in internal/lander/lander_test.go.

### S111-2: Stop before another write (#163, S163-2)

Given a queued or polling Lander, when global, class or self kill trips or
evaluation fails before the first or next PUT, return nonretryable KillSwitch
with flag context, release the slot and issue no further write. Cover missing
self checker and an unaffected other repository. An unrelated protection 405
returns BaseProtection without retry, bypass or fix. TestKillBeforeEachMerge
and TestProtectionStopsMerge exercise internal/lander/lander.go Lander.Land,
checkKill and merge. Evaluate Checker.Killed and TargetChecker.KilledForRepo
inside the loop immediately before MergePR and guard updateBranch too.

### S111-3: Admit only the current approval (#164, S164-1)

Given passing CI for X, when an absent, rejected, stale, unbound or incomplete
decision arrives, never authorize a merge. Ignore stale signals within the
original deadline. Honor a valid rejection. Mismatched CI cannot reach approval.
A valid X decision and proof produce exactly one pinned squash X → M and
distinct audit values. TestApprovedHeadEvidence in
internal/playbook/approved_head_test.go checks state, activity inputs and audit.
TestLandingEvidence in internal/lander/lander_test.go rejects malformed
requests before writes, including on already-merged reconciliation.

### S111-4: A base update cannot inherit approval (#164, S164-2)

Given approval for X, when behind initially or after a base 409, update only
with expected_head_sha X. If the resulting Y passes reverify, return
nonretryable HeadMoved and release the slot before attempting any merge of Y.
A retry of X must also refuse Y. A new reviewed run at Y may land Y.
TestUpdatedHeadNeedsApproval in internal/lander/lander_test.go covers both
routes, concurrent pushes and unchanged behavior outside self-hosting.

### S111-5: Repair invalidates evidence (#164, S164-3)

Given X approved and updated Y red, preserve #68's typed ChecksRedAfterUpdate
only for confirmed failure on Y. Release the slot, clear current decision,
approver and risk, retain historical audit, and fix Y within shared limits.
Given repaired Z, require CI, risk, policy and a fresh Z decision with proof.
Queued X and delayed Y approvals cannot release Z. Exhaustion, kill, unknown
verification and protection refusal never authorize a write to merge.
Extend TestUpdatedHeadRepeatsReview in internal/playbook/lander_autofix_test.go
and assert the sequence X, Y, Z and squash M across audit and activity calls.

### S111-6: Preserve history and terminal outcomes (#164, S164-4)

Given a late KillSwitch, end halted and audit step and flag. Protection or
inconsistent landing results fail without reporting landed or initiating repair.
TestLandingTerminalEvidence checks these outcomes in approved_head_test.go.
In test/e2e/e2e_test.go add TestApprovedHeadReplay with the local Temporal
server and fake ports. Replay sanitized pre-change history and new success
and recovery histories with the SDK replayer. Assert no nondeterminism and
exercise DefaultVersion explicitly in workflow tests.

## Non-functional

In internal/playbook/types.go extend LandRequest. In internal/playbook/workflow.go
version new behavior in run.execute and run.awaitHuman with workflow.GetVersion
(`approved-head-v1`, DefaultVersion, 1) before the first changed command.
Preserve #68 markers, old command order, timeouts and spend accounting.
In internal/lander/lander.go enforce evidence in Land before alreadyMerged
and after reverify. Keep locks bounded to an activity. No waiting for a
decision under lock. No credentials or raw histories in public evidence.

## Open questions

No new owner decision requested. #164 depends on #153 and #151 landing,
including resolution of #151's credential design and third review round.
