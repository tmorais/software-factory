# Spec 69: Authenticated self-hosting decisions

| Field | Value |
|---|---|
| Issue | #69, [S49-9 and S49-14](49-self-hosting.md) |
| Pillar / ADR | P09 / ADR-0022, ADR-0025, ADR-0015 |
| Status | Proposed |

## Problem
A caller can claim any name in a decision. Reviewers need evidence of who decided on which revision.

## Scope
Local factoryd HTTP admission, Temporal decision evidence and the read-only Console.
Temporal clients and workers are trusted infrastructure. Restrict direct Temporal access to operators.
Lander retry and branch protection belong to #111. No cutover or proof publication here.

## Contract
POST /v1/workorders/{id}/decision takes approve (boolean), by and optional reason.
[Spec 320](320-decision-auth.md) applies these tokens to submission and to decisions for every target repository.
For tmorais/software-factory (case insensitive), require head_sha (40 lowercase hex matching the waiting
workflow) and, on approval, proof_ref (the 64 lowercase hex SHA256 of PROOF.md). A rejection may omit proof.
Supply Authorization: Bearer <token> over trusted loopback only. Provision independent random tokens
(at least 32 random bytes encoded as hex) out of band to the owner and independent reviewer only.
Configure factoryd with their lowercase SHA256 digests of the exact token text in
FACTORY_DECISION_OWNER_SHA256 and FACTORY_DECISION_REVIEWER_SHA256 respectively.
An unset digest disables that identity. Duplicate digests disable both. Never expose credentials to
implementers or in Work Orders. Restart factoryd to rotate. This authenticates possession, not process identity.

### S69-1: Authorized decision
- Given a waiting self-target gate and matching credentials for owner or agent://reviewer/pr-reviewer@software-factory
- When the caller supplies the matching by and valid evidence
- Then send the authenticated decision and return 202. Reviewer delegation covers feature, refactor and bugfix through A2 only.
- Test level: HTTP integration

### S69-2: Denied decision
- Given a self-target gate
- When credentials are missing, ambiguous, mismatched or out of scope
- Then return 401 (missing or ambiguous credentials) or 403, record gate.human-denied without raw caller input (bounded for callers with no recognised token, spec 320) and leave the gate waiting.
  Invalid evidence returns 400, a stale revision 409, and unavailable verification or audit 503. None signal.
  If the store has yet to enter awaiting-human while the workflow is waiting, audit the conflict
  and return 409, or 503 if audit fails.
- Test level: HTTP integration

### S69-3: Decision evidence
- Given a waiting run
- When it accepts an approval or rejection
- Then gate.human-decided and run.decision record by, approve, head_sha and supplied proof_ref.
  Legacy external calls can omit evidence and use the workflow head. Console detail shows the verdict,
  decider and decided revision independently of merge SHA.
- Test level: Temporal workflow and Console unit

### S69-4: Keep sensitive decision text out of durable records
- Given a decision with a planted credential in its reason
- When the API sends it or a workflow consumes a legacy signal
- Then discard approval text, replace credential-bearing rejection text with the whole reason `details redacted` (no "rejected by" prefix),
  and retain only evidence in run.decision. GET and audit must omit the credential.
  Screen standalone HTTP Basic credentials even with nonbreaking whitespace before signaling
  and during legacy signal consumption. Preserve ordinary prose such as “missing basic tests”.
  Preserve safe explanations for #67 as a single line up to 500 characters. Pattern screening
  cannot detect arbitrary unlabeled secrets. Never include credentials in free text.
- Test level: HTTP and Temporal integration

### S69-5: Limit direct Temporal access
- Given the local Compose stack
- When it publishes Temporal gRPC and UI ports
- Then both bind to IPv4 loopback. Operators must still isolate local clients and container networks
  before provisioning any credentials.
- Test level: Compose contract

## Open questions
None.
