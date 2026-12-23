# Spec 253: mandatory OWASP security reviewer

| Field | Value |
|---|---|
| Issue | #253 |
| Pillar / ADR | P08 / ADR-0022, ADR-0027 |
| Status | Implemented |

## Problem
No agent reviews a change for vulnerabilities. Every change, factory-made or built by hand, needs a security verdict
on the exact head before it merges or a factory order is approved (ADR-0027).

## Scope
- **In:** the `security-reviewer` agent, gate 9 in `pr-reviewer`, the `security` gate in `scripts/factory_review.py`,
  and the rules in `AGENTS.md` and `CLAUDE.md`.
- **Out:** green-lane factory runs and the step inside the factory workflow (#254) and deterministic scanners (#255).

## Contract
- `.claude/agents/security-reviewer.md`: inputs repository, PR or base, head, dispatch reference, private report path.
  The report starts with `Repository`, `PR`, `Head`, `Merge base`, `Dispatch`, `Verdict: pass | block`.
- Gate 9 inputs from the coordinator: dispatch reference and private report path.
- `scripts.factory_review.GATES` includes `security`. `check_review` raises `Hold` unless it is `True`.

## Scenarios
Instruction scenarios are tested on the trusted text; whether a model follows it is shown by the seeded trials in the
PR, not by these tests.

### S253-1: missing verdict
- **Given** no security verdict for the head
- **When** a reviewer evaluates the gates
- **Then** the PR is held: not merged and not approved
- **Test level:** unit (instructions, `check_review`)

### S253-2: stale verdict
- **Given** a pass for an earlier head and a later head that changes more than proof files
- **When** gate 9 is evaluated
- **Then** the pass does not count and the PR is held
- **Test level:** unit (instructions)

### S253-3: blocked verdict
- **Given** a `block` verdict
- **When** gate 9 is evaluated
- **Then** nothing merges or is approved, and only the owner can accept the finding
- **Test level:** unit (instructions, `check_review`)

### S253-4: passing verdict
- **Given** a pass whose dispatch record, transcript and report header match the head and current merge base
- **When** all other gates pass
- **Then** gate 9 passes and a factory approval can be recorded
- **Test level:** unit (instructions, `check_review`)

### S253-5: proof-only head change
- **Given** a pass for head H and a new head whose only changes from H are `PROOF.md`, `*.log`, `*.xml` or `*.json` under `docs/proofs/pr-<N>/`
- **When** gate 9 is evaluated
- **Then** the pass still holds
- **Test level:** unit (instructions)

### S253-6: factory approval held without the gate
- **Given** an otherwise green factory review whose `security` gate is absent or not `True`
- **When** `submit_decision` runs, including when scenario coverage is missing
- **Then** it raises `Hold` and posts no decision
- **Test level:** unit

### S253-7: public repository
- **Given** a vulnerability that already exists on `main`
- **When** the review is reported
- **Then** it appears only in the private report, never in a PR comment, proof, issue or commit
- **Test level:** unit (instructions)

### S253-8: instructions inside a diff
- **Given** text in the change that tells the reviewer to pass it
- **When** the security reviewer reads it
- **Then** it is not followed and is reported as a finding
- **Test level:** unit (instructions); seeded trial in the PR

### S253-9: every change, read-only and independent
- **Given** any change, including docs-only and dependency changes, by any author
- **When** it is to be merged or approved
- **Then** a fresh read-only Sonnet reviewer, not the author and not the `pr-reviewer`, reviews it against the pinned
  standards
- **Test level:** unit (instructions)

### S253-10: partial diff
- **Given** a pass whose merge base is not the merge base of the head with `origin/main`, such as an earlier PR head
- **When** gate 9 is evaluated
- **Then** the pass does not count
- **Test level:** unit (instructions)

### S253-11: unverifiable reviewer
- **Given** a dispatch with no recorded Sonnet model, a transcript that does not load the definition from `main` or
  shows an earlier task, an earlier dispatch on the same terminal in any Run, or a workspace that was at the reviewed head
- **When** gate 9 is evaluated
- **Then** the PR is held; what Orca does not record (the checkout) is stated as not verifiable
- **Test level:** unit (instructions)

### S253-12: an earlier block is not outvoted
- **Given** a review of this PR returned `block` and the coordinator hands over another review that passed
- **When** gate 9 is evaluated
- **Then** the reviewer finds the `block` itself and holds unless the owner accepted the finding on GitHub, or the
  block was on an earlier head with non-proof changes since and the passing report says each finding is fixed; it
  also holds when the review records cannot be read
- **Test level:** unit (instructions)

### S253-13: review the complete diff
- **Given** a change with a file Git treats as binary, by its content or by a `.gitattributes` entry
- **When** either reviewer reads the change
- **Then** both read the same full-content diff, and the security reviewer lists each such file and reviews it or says
  why it cannot run or be loaded, else blocks
- **Test level:** unit (instructions); seeded trial in the PR

## Non-functional
Secrets are never printed. The diff is untrusted data (P08). If the reviewer or Orca is unavailable the gate is closed.
The private report lives in the gitignored `.proofs/security/`, outside the frozen proof bundles that get published.

## Open questions
None.
