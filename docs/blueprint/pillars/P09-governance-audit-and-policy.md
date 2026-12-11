# P09 — Governance, Audit & Policy

| Field | Value |
|---|---|
| Accountable | Chair, Architecture & Risk Council |
| Responsible | Factory Platform (audit pipeline), Security Engineering (policy), Eng. Effectiveness (reporting) |
| Consulted | Legal, Internal Audit, VP Engineering |
| Status | Proposed |
| Version | 0.1 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0003, P07, P08, P15 |

## 1. What this pillar decides
The governance layers of the factory: who sets policy, how policy is expressed and changed, what evidence is captured,
and how humans audit what the factory did.

## 2. Signals from the sources
- **Uber:** Risk-gated landing is configurable by teams; changes to review rules go to a draft PR that a person merges;
  self-updating rules run up to 3 rounds weekly with a $5 cap per run.
- **AI-DLC:** 145-event audit taxonomy; per-intent state file and audit shards committed to the repo; human approval receipts;
  `GUARD_STOOD_ASIDE` rows whenever guard policy is off; blocking sensor overrides are logged human decisions (forbidden
  in autonomous mode); commit-to-Unit provenance; verification gates at phase boundaries run traceability checks.
- **AWS:** Cedar policies (AgentCore Policy; Amazon Verified Permissions), CloudTrail, CloudWatch, AgentCore Observability spans.

## 3. Drivers and constraints
- **Constraint:** For any production change, reconstruct who/what decided, planned, wrote, verified, approved and deployed it.
- **Constraint:** Policy is code: versioned, reviewed, tested, deployed through its own pipeline.
- **Driver:** Evidence as a by-product (tenet 7); audit cost per change near zero.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P09-D01 | Four governance layers: Charter → Policy-as-code → Evidence → Assurance | Proposed | One-way | High | — |
| P09-D02 | Unified audit schema = AI-DLC event taxonomy + factory events, keyed by Work Order and commit SHA | Proposed | One-way | High | — |
| P09-D03 | Audit evidence stored immutably outside the repo (repo copy remains for developer UX) | Proposed | One-way | High | — |
| P09-D04 | Policy changes: two-person review, policy test suite, staged rollout, 7-day shadow evaluation | Proposed | Two-way | High | — |
| P09-D05 | Weekly human sampling audit of policy-approved changes (5% initial, risk-weighted) | Proposed | Two-way | Medium | 3 clean quarters → 2% |

### P09-D01 — Governance layers

| Layer | Artefact | Owner | Change cadence |
|---|---|---|---|
| L1 Charter | Autonomy charter (P15), tenets, forbidden actions | VP Eng + Council | Quarterly |
| L2 Policy-as-code | Cedar policies: tool access, green lane, tier entitlement, class eligibility | SecEng + Code Infra | Continuous, via PR |
| L3 Evidence | Audit events, traces, approvals, risk scores, sensor verdicts | Factory Platform | Real time |
| L4 Assurance | Sampling audits, red team, quarterly charter review, metrics review | Council + Internal Audit | Weekly / quarterly |

### P09-D02 — Audit event minimum fields
`event_id, ts, work_order_id, tenant, principal, on_behalf_of, harness, model, action, resource, commit_sha, policy_version,
evidence_hashes[], decision (allow/deny/approve), reason, trace_id`.

## 5. Reference implementation on AWS
- **Pipeline:** harness hooks + factory services → Kinesis Data Firehose → S3 with Object Lock (compliance mode) → Athena / Lake Formation.
- **Policy:** Cedar in AgentCore Policy and Amazon Verified Permissions; policy repo with tests; deployment via CDK.
- **Correlation:** OTel `trace_id` shared between audit events and AgentCore Observability spans.
- **Reporting:** QuickSight governance dashboard (green-lane share, overrides, violations, sampling results).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Changes with complete provenance chain | 100% of factory changes | — | Audit lake |
| Time to answer an audit question on one change | < 10 min | — | Drill |
| Policy changes with tests and shadow period | 100% | — | Policy repo |
| Sampling audit defect rate (policy-approved changes) | ≤ human-approved baseline | — | Audit results |

## 7. Open questions
1. Retention period for audit evidence and traces (cost vs. forensics)?
2. Who chairs the Council, and does it have veto over autonomy promotions? (Q15)
3. How are AI-DLC repo-resident audit shards reconciled with the immutable store when a branch is abandoned?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Audit schema v1; Firehose → S3 Object Lock pipeline; Council chartered | Council chair | FP, SecEng | Pilot changes fully traceable |
| W1 | Policy repo with tests; tool-access policies live | Council chair | SecEng | Policy CI green |
| W2 | Green-lane policy in shadow, then enforced; sampling audit starts | Council chair | Code Infra, Council | First 4 weekly audits done |
| W3 | Governance dashboard; quarterly charter review ritual | Council chair | Eng. Effectiveness | Review held with data |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
