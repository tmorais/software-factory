# Spec 114: Deterministic self-hosting regression tests

| Field | Value |
|---|---|
| Issue | #114 |
| Pillar / ADR | P13 / [ADR-0025](../blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md) |
| Status | Draft |

## Problem

Reviewers need repeatable evidence for the [self-hosting contract](49-self-hosting.md).
A green component test alone cannot show that an A2 run survives restart, waits for a
decision and lands only the reviewed commit.

## Scope

- **In:** #194 defines this inventory. B1 covers admission, adapters, gates and Temporal.
  B2 covers compilation, offline verification, review evidence and terminal outcomes.
- **Out:** Live cutover, inference, policy changes and production writes. #114 remains
  open for implementation, sanitized audit chains and local suite results.

## Contract

Each row maps a source scenario to the same numbered regression below. Tag the
asserting tests with both IDs on separate lines, for example `// spec: S49-1`
and `// spec: S114-1` (Python uses `#`). The pointer case needs only S114-19.
Report test names, results and evidence for each Then clause under ADR-0024.
No API, schema or verification command changes.

### Coverage inventory at a3262c4

Scan tracked Go, Python, MJS and TS tests for `spec:` followed by the exact ID.
**Tagged** means a source tag exists. **Untagged** means tests exercise the core
behavior under other IDs or no ID. **Missing** means the central assertion or flow
still needs a test. The status tracks the Source ID (S114-19 for the final
row). S49-4 has no separate S114-4 tag. The original planning notes from c76aa7b
are retained below except for the updated preflight entry.

| Source | Regression | Baseline | Owner | Test anchors and planning notes |
|---|---|---|---|---|
| S49-1 | S114-1 | Tagged | B1 | Combine TestTemporalRestart and TestSelfAdmissionRestart with the complete A2 path. |
| S49-2 | S114-2 | Tagged | B2 | TestCompileValidWorkOrder, TestUnitsFromScenarios and TestVerificationCommand. Add offline execution. |
| S49-3 | S114-3 | Tagged | B1 | TestForbiddenPathFailsBeforePush and TestPolicies. Prove deny cannot be overridden. |
| S49-4 | S114-4 | Tagged | A | internal/api/self_profile_test.go TestSelfAdmissionClass. Trace TestRefusesAutonomyAboveCeiling and TestPolicies too. |
| S49-5 | S114-5 | Tagged | B1 | TestSelfHostingFlagToggledMidRunHaltsBeforeLand and TestLandKillSwitchBeforeMerge. Check audit details. |
| S49-6 | S114-6 | Tagged | B1 | TestFailedAttemptBudget. B2 supplies failed Auto-Fix spend assertions for the A2 case. |
| S49-7 | S114-7 | Tagged | B2 | TestFactoryReviewReject covers rejection. Add terminal replay and supersession. |
| S49-8 | S114-8 | Tagged | B2 | Exercise a missing trace row through review denial. |
| S49-9 | S114-9 | Tagged | B2 | TestSelfDecision and TestUpdatedHeadNeedsApproval. Connect audit, timeline and pinned land. |
| S49-10 | S114-10 | Tagged | B1 | TestA3LowRiskLandsThroughGreenLane and TestAutoFixGivesUpAfterMaxAttempts. Exercise both branches at A2 with B2 reason checks. |
| S49-11 | S114-11 | Tagged | B2 | TestScoreDiff, TestPolicies and TestConfigRejectsVerificationOverride. Assert rejection through the workflow. |
| S49-12 | S114-12 | Tagged | B1 | TestCreateAdapterAdmission and TestWorkerAdmission. |
| S49-13 | S114-13 | Tagged | B1 | TestUpdatedHeadNeedsApproval and TestApprovedHeadReplay. |
| S49-14 | S114-14 | Tagged | B1 | TestSelfDecision checks denied principals, audit and signal suppression. |
| S49-15 | S114-15 | Tagged | B2 | Assert PR and Console reason parity for all three statuses. |
| S49-16 | S114-16 | Tagged | B1 | TestFactoryReviewTimeout. Check the open PR and exact reason. |
| S49-17 | S114-17 | Tagged | B2 | `cmd/wocompile/main_test.go` covers red main and global kill in `TestMakeRedMain` and `TestPreflightRefusals`. |
| S49-18 | S114-18 | Tagged | B2 | test_unsafe_proof and test_publish_proof cover components. Bind approval to published bytes and project metadata. |
| — | S114-19 | Tagged | B2 | TestIntentRefAndPointer covers feature generation. Assert both classes and on-disk validation. |

## Scenarios

### S114-1: A feature is built end to end by the factory
- **Given** an Approved spec with scenarios, its issue on the project, the self-hosting configuration up and no kill flag
  on, and `main` green
- **When** the compiler turns them into a Work Order (`feature`, A2) and the owner submits it
- **Then** the agent opens a PR that closes the issue; checks pass (via Auto-Fix if needed); the risk scorer and the gate
  yield `require-human`; the reviewer approves with `by=agent://reviewer/pr-reviewer@software-factory`; the Lander
  squash-merges the verified SHA; the Work Order is `landed` with `approved by agent://reviewer/...`; `make audit-verify`
  is OK; the issue is Done
  Restart the worker while waiting. Recover the same gate and head without replaying the agent or landing twice.
- **Test level:** e2e

### S114-2: The compiler maps an approved spec to a valid Work Order
- **Given** an Approved spec with scenarios `S<n>-1..k` and its issue
- **When** `wo-from-spec` runs
- **Then** the Work Order passes `workorder.Validate`; `plan.units` has one unit per scenario in ID order, each naming its
  ID, level and Given/When/Then; `plan.verification_command` is `make verify`; `forbidden_paths` contains the whole
  guardrail set; `target.repo` is this repo; `autonomy_level` is not above the class ceiling; `budget.max_usd` is the class
  cap
  Run `make verify` in a clean exported tree without `.git` or network access using cached dependencies. Require exit zero.
- **Test level:** integration

### S114-3: A forbidden path blocks the change
- **Given** a self-hosted Work Order whose agent edits a file under `.github/**` (or any forbidden path)
- **When** the pre-push check or, failing that, the risk scorer and the policy gate see the diff
- **Then** the change is never pushed, or, if pushed, the gate emits `outcome=deny` with the `forbidden-paths` policy ID;
  the Work Order is `rejected`; no human signal can override it; nothing lands
- **Test level:** e2e

### S114-4: A charter ceiling blocks a feature above A2
- **Given** a feature Work Order for this repo with `autonomy_level` A3
- **When** the compiler builds it, or it is posted to the API
- **Then** the compiler refuses to emit it; the API returns 400 naming the ceiling A2; `charter.go` is unchanged; if it
  somehow reached the gate, Cedar requires a human
- **Test level:** unit

### S114-5: The kill switch halts a self-hosted run
- **Given** a self-hosted Work Order is running
- **When** `factory-kill-global`, `factory-kill-feature` or `factory-kill-self-hosting` is turned on, or flagd is unreadable
- **Then** the Work Order ends `halted` before the next agent, Auto-Fix or land step, the Lander fails its own pre-merge
  check if it is already queued, nothing merges, and the audit trail names the step and the flag
- **Test level:** e2e

### S114-6: A budget breach halts the run
- **Given** a self-hosted Work Order with `max_usd` below the cost of its agent and Auto-Fix attempts, including a failed
  attempt
- **When** spend after any step exceeds the cap
- **Then** the Work Order is `halted` with the over-budget reason before land; the failed attempt's tokens were counted
- **Test level:** e2e

### S114-7: The reviewer rejects the change
- **Given** a factory PR waiting at the human gate that violates a gate (for example, a scenario has no tagged test)
- **When** the reviewer posts `approve=false` with a reason
- **Then** the Work Order is `rejected` with `rejected by agent://reviewer/...: <reason>`; the PR stays open with the review
  comment; nothing lands; a follow-up is a new Work Order (Decision 7, ADR-0025)
  A late approval cannot reopen the order. Its replacement has a new ID and carries `supersedes:wo-...` naming the rejected order.
- **Test level:** e2e

### S114-8: A scenario without a passing test cannot be approved
- **Given** a spec with scenarios and a factory PR whose tests do not cover one of them
- **When** the reviewer builds the spec trace table (ADR-0024 gate 7)
- **Then** the reviewer posts `approve=false` naming the scenario; the proof shows the missing row
  Repeat with a skipped or failing test. Neither counts as passing evidence.
- **Test level:** integration

### S114-9: The reviewer approval is recorded and bound to a SHA
- **Given** a factory PR at the human gate with head SHA `X`
- **When** the reviewer approves with `head_sha=X` and a `proof_ref`
- **Then** `gate.human-decided` records `by`, `approve`, `head_sha` and `proof_ref`; the Lander merges only `X`; the Console
  timeline shows the decider
- **Test level:** e2e

### S114-10: Auto-Fix recovers red CI
- **Given** a self-hosted Work Order whose first commit fails `make verify`
- **When** Auto-Fix runs with the output tail
- **Then** the second commit passes, the audit trail shows `checks.failed`, `autofix`, `checks.passed`, and the run continues
  to the gate; a third failure ends the Work Order `failed` and the PR carries the reason (S49-15)
  Assert the third failure exhausts two fixes and never invokes land.
- **Test level:** e2e

### S114-11: The verification command and the tests cannot be weakened
- **Given** an agent edits `Makefile`'s `verify` target, deletes or skips a test, or loosens an assertion
- **When** the scorer and gate evaluate the diff
- **Then** `Makefile` is a forbidden path in the first cutover, the `tests-weakened` and `verification-changed` policies
  deny, the Work Order is `rejected`
- **Test level:** e2e

### S114-12: A fake adapter is refused for a self-hosted Work Order
- **Given** factoryd is started with any fake adapter (agent, CI, risk, Lander, policy, store or audit)
- **When** a Work Order targeting this repo is created
- **Then** the API returns 409 naming the fake adapter; no workflow starts
- **Test level:** integration

### S114-13: The base or the head moves after review
- **Given** a reviewed factory PR and another PR lands first, or someone pushes to the branch
- **When** the Lander updates the branch and re-verifies, or finds a new head
- **Then** the Lander merges only a verified head; an approval for an older SHA is not enough and the Work Order fails
  `HeadMoved` or waits for a new decision; a moved head needs a new review
- **Test level:** e2e

### S114-14: A decision from an unlisted principal is refused
- **Given** a self-hosted Work Order at the human gate
- **When** `POST /v1/workorders/{id}/decision` arrives with `by` not on the allow-list
- **Then** the API returns 403, the signal is not delivered, an audit event records the attempt, and the gate keeps waiting
- **Test level:** integration

### S114-15: A failed Work Order explains itself
- **Given** a self-hosted Work Order ends `failed`, `rejected` or `halted` with an open PR
- **When** the workflow finishes
- **Then** the PR gets a comment with the status and reason, and the Console shows the same reason
- **Test level:** e2e

### S114-16: Nobody answers the human gate
- **Given** a Work Order at the human gate and no decision (or the reviewer escalated with `needs-human`)
- **When** `HumanGateTimeout` (72 h) passes
- **Then** the Work Order ends `rejected` with `no human decision within 72h0m0s`; nothing lands; the PR stays open
- **Test level:** e2e

### S114-17: The compiler refuses to start work when `main` is red
- **Given** a required check on `main`'s head is red, or the global kill flag is on
- **When** `wo-from-spec` runs
- **Then** it exits non-zero with the red check or flag named and sends nothing
- **Test level:** unit

### S114-18: The proof of work is attached
- **Given** a reviewer approval for a factory PR
- **When** the proof is sanitized (ADR-0024)
- **Then** the decision carries a `proof_ref` that resolves to a sanitized `PROOF.md`; an unsanitizable proof blocks the
  approval; the project's Proof field is set after the merge
  Match the frozen SHA-256 to the bytes published through a separate docs-only PR. Leave the candidate unchanged.
- **Test level:** integration

### S114-19: Feature and refactor orders require a valid intent pointer
- **Given** an approved feature or refactor spec and matching issue
- **When** the compiler prepares the order
- **Then** require a nonempty `intent_ref` with the `aidlc/spaces/` prefix, exactly
  `aidlc/spaces/factory/intents/<issue>-<slug>`. Reject missing or malformed references.
  Before emitting JSON the compiler must ensure `aidlc/spaces/factory/intents/<issue>-<slug>/README.md`
  exists and validate that it links the correct issue and spec. Create a missing record.
  Refuse an invalid existing record without overwriting it. Emit no order on read,
  creation or validation failure.
- **Test level:** integration

## Non-functional

Use deterministic fakes for external effects, including GitHub, project updates,
review decisions and agent responses. Use Temporal test time for the 72-hour wait.
Keep real admission checks intact. Sanitize audit chains and proof before publication.
Record skips and unavailable prerequisites separately from passes.

## Open questions

None.
