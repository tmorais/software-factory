# Spec 112: Independent review and proof for factory PRs

| Field | Value |
|---|---|
| Issue | #112 under #49 |
| Pillar / ADR | P09 / ADR-0025, ADR-0021, ADR-0022, ADR-0024 |
| Status | Draft for planning. Guardrail approval outstanding. |

## Problem and scope

The ordinary reviewer pushes proof and squash-merges. Either operation on a
factory PR breaks the binding between verified code, decision and factory land.
Apply S49-7/8/9/16/18 to self-hosted Work Orders. Keep coordination manual,
leave landing to the factory and use synthetic fixtures throughout this work.
No new workflow steps, credentials, live self-target exercise or policy changes.

## Contract and implementation map

Each child adds its own linked spec and test tags alongside the parent tags
below. New helper names are proposed. Run helpers from trusted code outside
the candidate checkout. Keep credentials out of candidate commands and logs.

| Child | Files and symbols | Dependencies |
|---|---|---|
| #155 | New scripts/factory_proof.py staged by the reviewer via stage_proof, verify_publication. Reuse scripts/sanitize_proof.py refusal and run. New agents/tests/test_factory_proof.py | Main with #107 |
| #156 | internal/api/readmodel.go System and (*Server).system, internal/api/api.go Server, cmd/factoryd/main.go main for the configured self repo. New internal/api/review_kill_test.go | Main |
| #158 | New scripts/factory_review.py check_review and submit_decision, agents/tests/test_factory_review.py and internal/playbook/factory_review_test.go using newHarness and run.awaitHuman through the workflow | #155, #156 and #69 PR #151 as merged |
| #161 | Owner escalation before any guardrail edits. AGENTS.md review and proof rules, CLAUDE.md coordinator handoff, .claude/agents/pr-reviewer.md routing, gates, proof and merge instructions. New agents/tests/test_factory_review_routing.py | #158, owner clearance |

## Scenarios and acceptance tests

### S112-1: Freeze the reviewed bytes
- **Given** synthetic gate logs, head H and a reviewer-written PROOF.md with a removable canary,
- **When** test_stage_proof runs in an isolated trusted repo under .proofs/pr-N/H/,
- **Then** sanitize the whole directory in place and repeat with --check. Only after both succeed, freeze the bundle and compute the 64 lowercase hex SHA256 of the exact sanitized PROOF.md bytes. Assert against a fixture including a trailing newline. The factory branch stays at H.

### S112-2: Refuse unsafe evidence
- **Given** an escaping path or symlink, absent summary, unsupported binary, sanitizer error or residual sensitive data,
- **When** test_unsafe_proof attempts staging,
- **Then** stop before hashing for approval, uploading or submitting approval. Keep raw evidence private. Never bypass #107 or publish a partial bundle.

### S112-3: Read the effective kill state
- **Given** the configured self repo and a work class,
- **When** TestReviewKillState requests GET /v1/system with fake global, class and killswitch.TargetChecker.KilledForRepo results,
- **Then** expose a separate self_hosting_kill object with killed and safe error fields alongside existing kill_switch rows. Test default and overridden repo, on, off, missing checker and evaluation error. Missing or unreadable means killed. Preserve class ordering and global/class evaluation. Never expose provider error details.

### S112-4: Submit only for a fully reviewed head
- **Given** a fresh independent reviewer, waiting Work Order, matched repo/PR and head H, all eight gates green including independent lint, unit, e2e, isolated Postgres and scenario trace, and frozen proof,
- **When** test_review_decision re-reads the Work Order, forge head, effective global/class and self-hosting kill state immediately before submission,
- **Then** only on agreement and clear flags POST once to /v1/workorders/{id}/decision as agent://reviewer/pr-reviewer@software-factory with approve=true, head_sha=H and proof_ref from S112-1. Verify recorded identity, head and digest. Use #151's merged authentication and payload. No merge or push. Changed head invalidates review. Unknown, killed, stale, incomplete, ambiguous response or API refusal stops progress without blind retry.

### S112-5: Reject missing coverage
- **Given** green suites but an unmapped scenario, a skipped sole test or a test without a meaningful assertion,
- **When** test_missing_coverage checks the reviewer's scenario → test → file:line → assertion → result table,
- **Then** report the gap and submit approve=false for the still-waiting matched H under the same safety checks. TestFactoryReviewReject verifies rejected status and zero land calls with fakes. A failed proof check alone must never produce approval.

### S112-6: Hold escalation
- **Given** an unresolved needs-human escalation,
- **When** test_escalation withholds the decision and TestFactoryReviewTimeout advances Temporal test time,
- **Then** remain waiting just before 72 hours, reject at the default deadline with no land, and ignore late clearance. Earlier clearance requires checking scope against the current diff and repeating gates before a decision. No real sleep or automated owner response.

### S112-7: Route before any mutation
- **Given** ordinary, confirmed factory and conflicting linkage fixtures,
- **When** test_review_routing exercises the coordinator checklist and verifies reviewer instructions,
- **Then** only dispatch a fresh Sonnet pr-reviewer for a verified factory PR at awaiting-human. Ambiguous linkage holds. Never push to, enqueue or merge a factory PR as reviewer. Verify ordinary proof commit, pinned squash merge and main CI checks remain intact. Record a dry-run transcript with fake operations in addition to instruction checks.

### S112-8: Publish and reconcile
- **Given** recorded approval for H with digest D,
- **When** test_publish_proof simulates the reviewer opening a separate tracked docs-only PR from main with its own issue, exemption and independent review,
- **Then** publish the frozen bundle under docs/proofs/pr-N/ for factory PR N. The publication reviewer checks provenance and adds its own ordinary proof under its own number. Compare the published raw blob byte-for-byte and by digest to D, and confirm factory PR head H before publication and after docs merge. Only then set the factory issue's Project Proof to the main PROOF.md URL and link sanitized evidence. Test tampering, moved head, pending merge, failed field write and idempotent retry. Hold discrepancies for investigation, never rewrite evidence or claim completion.

## Verification and open decisions

Run make lint, make test, make test-e2e and make test-pg. Trace each scenario
to executable assertions and retain sanitized results before closing #112.
#161 requires explicit clearance for factory routing and the proof-path
exception on tracked publication PRs. #158 follows the final #151 identity
and decision contract. Neither dependency authorizes a live run.
