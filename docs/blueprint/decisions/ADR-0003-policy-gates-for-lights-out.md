# ADR-0003 — Policy gates replace human gates only for chartered work classes

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way (Council approval) — changes accountability for production changes |
| Date | 2026-12-10 |
| Deciders | VP Engineering, CISO delegate, Chief Architect, Dir. SRE |
| Pillars affected | P02, P07, P09, P15 |
| Revisit trigger | Any Sev1/Sev2 attributed to a policy-gated change; or green-lane change failure rate > human baseline for 4 weeks |

## Context
- AI-DLC requires a real human message to approve a gate. Scopes, per-work settings and Guard Policy do not lower that;
  only `AIDLC_SKIP_HUMAN_PRESENCE_GUARD=1` (machine-wide or recorded bypass) does, and AI-DLC announces it.
- Uber's Risk-Gated Landing gives low-risk changes a bot approval stamp valid only for that commit, after re-running checks:
  no high-risk AI Review findings, green CI, clean security scan, low risk score and blast radius, enrolled policy paths.
  ~40% of enrolled projects' changes land that way.
- Lights-out for work classes is the 18-month target.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** the policy gate evaluates the same Cedar policies with the in-house evaluator (Cedar Go library) only; AgentCore Policy is `aws` only.

We will **not** bypass AI-DLC human gates globally. Instead:
1. **Plan-heavy classes** (feature, enterprise, refactor with design impact) run through AI-DLC with human gates.
2. **Chartered classes** (P15: dependency upgrade, CVE patch, flaky-test repair, codemod migration, reproducible bugfix) run
   as **factory playbooks** outside the AI-DLC conductor, with a **policy gate** that evaluates the same evidence a human
   would, expressed as Cedar policy and evaluated at landing time against the exact commit.
3. A policy approval is a first-class audit event, signed by the factory's approval principal, bound to commit SHA,
   policy version and evidence hashes.

## Policy gate (illustrative Cedar)

```cedar
permit (
  principal == Factory::Approver::"green-lane",
  action == Action::"approve_land",
  resource
) when {
  resource.work_class in context.charter.allowed_classes &&
  resource.autonomy_level >= 3 &&
  resource.ci_status == "green" &&
  resource.ai_review.max_severity != "high" &&
  resource.security_scan == "clean" &&
  resource.risk_score <= context.charter.risk_ceiling &&
  resource.blast_radius <= context.charter.blast_radius_ceiling &&
  !resource.touches_forbidden_paths &&
  resource.tests_deleted == 0 && resource.assertions_relaxed == 0
};
```

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| A. Global AI-DLC bypass flag in factory runtimes | Simple | Removes the human gate from *every* class, including plan-heavy work; audit shows bypass, not policy | Too blunt |
| B. Humans approve everything | Safest perception | Caps autonomy; reviewers rubber-stamp at agent volume | Fails the 18-month target |
| **C. Class-scoped policy gates** | Autonomy where evidence supports it; humans where judgment matters | Policy authoring and audit burden; risk model must be good | **Chosen** |

## Consequences
- **Positive:** Clear accountability: humans own the charter and policy; the factory owns execution within it.
- **Negative:** Policy-as-code becomes production-critical; needs its own review, tests and change control.
- **Risks:** Policy too permissive → weekly 5% sampling audit by humans of policy-approved changes (P09).

## Fitness function
- Change failure rate of policy-approved changes ≤ human-approved baseline.
- 100% of policy approvals reproducible from stored evidence.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
