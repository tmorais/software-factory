# P15 — Autonomy Charter (Lights-out by Work Class)

| Field | Value |
|---|---|
| Accountable | VP Engineering |
| Responsible | Factory Platform, Code Infrastructure, Security Engineering, SRE |
| Consulted | Architecture & Risk Council, owning teams of enrolled repos |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 (quarterly charter review) |
| Related | ADR-0003, ADR-0004, P02, P07, P08, P09 |

## 1. What this pillar decides
Which classes of work may run without a human in the loop, the autonomy levels a class passes through, the evidence
required to promote or demote a class, who decides, and the kill switch.

## 2. Signals from the sources
- **Uber:** ~15% of all PRs from Minion with ~60% land rate; ~5% of PRs from automated maintenance; ~4K Auto-Fix PRs/month;
  ~40% of enrolled projects' changes through the green lane; scheduled and self-improvement loops; self-repairing main in progress.
  Work mix shifted away from cleanup (20% → 6%) and migrations (9% → 2%).
- **AI-DLC:** Construction autonomy grant is a human decision at runtime; blocking-sensor overrides are forbidden in autonomous
  mode; Bugfix, Refactor and Security-patch profiles already minimize ceremony.
- **AWS:** Kiro autonomous agent, AWS Security Agent and AWS DevOps Agent position autonomous, long-running agents as a product category.

## 3. Drivers and constraints
- **Constraint:** Autonomy is per work class × repository, never per team or per person (tenet 3).
- **Constraint:** Promotion requires capacity check (ADR-0004) and policy gate (ADR-0003).
- **Constraint:** Forbidden actions (P08-D06) and forbidden paths are never in scope.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P15-D01 | Five autonomy levels A0–A4 (below) | Proposed | One-way | High | — |
| P15-D02 | First five chartered classes (below), each with entry criteria | Proposed | Two-way | Medium | H3 or class-specific kill criterion |
| P15-D03 | Promotion is evidence-based, one level at a time, minimum dwell time per level | Proposed | Two-way | High | — |
| P15-D04 | Automatic demotion on guardrail breach; global and per-class kill switch | Proposed | One-way | High | — |
| P15-D05 | Decision rights: Council promotes to A3/A4; pillar lead promotes to A1/A2; any SRE on-call can kill | Proposed | One-way | High | — |

### P15-D01 — Autonomy levels

| Level | Name | Agent does | Human does | Gate |
|---|---|---|---|---|
| A0 | Shadow | Produces PR in shadow branch; never opened | Compares to human outcome | — |
| A1 | Suggest | Opens PR | Reviews and lands | Human |
| A2 | Supervised | Opens PR, self-heals CI, answers review | Approves | Human |
| A3 | Green lane | Opens PR, self-heals, lands via policy gate | Samples (audit) | Policy |
| A4 | Lights-out | Signal → PR → land → progressive deploy → verify | Owns charter, audits, handles escalations | Policy + canary auto-rollback |

### P15-D02 — First chartered classes

| Class | Trigger signal | Entry criteria (per repo) | Target level by M18 | Class-specific kill criterion |
|---|---|---|---|---|
| Dependency upgrade (minor/patch) | Renovate-style feed | Changed-line coverage ≥ 70%; contract tests present; canary available | A4 | Any revert caused by behavioral change in 30 days |
| CVE patch (non-breaking fix available) | Inspector/ECR or SCA findings | Same as above + security scan clean after fix | A4 | Patch introduces new finding ≥ medium |
| Flaky test repair | CI flaky detector | Test ownership known; repair limited to test code or test infra | A4 | Any assertion weakened (policy should block) |
| Codemod migration (campaign) | Approved campaign plan (AI-DLC `refactor`) | Codemod deterministic part ≥ 80%; per-repo opt-in | A3 → A4 | Revert rate > 2× baseline for campaign |
| Reproducible bugfix | Issue with failing repro test, or incident with known runbook | Repro test exists before fix; blast radius ≤ low | A3 | Escaped defect linked to class in 30 days |

### P15-D03 — Promotion evidence

| From → To | Minimum dwell | Evidence required |
|---|---|---|
| A0 → A1 | 4 weeks | ≥ 50 shadow runs; agent outcome ≥ human-equivalent on ≥ 80% |
| A1 → A2 | 4 weeks | Land rate ≥ 60%; review comments per PR ≤ human baseline |
| A2 → A3 | 8 weeks | Revert rate ≤ human baseline; zero policy violations; capacity check passed |
| A3 → A4 | 12 weeks | Green-lane CFR ≤ human; canary auto-rollback proven in drills; sampling audit clean 8 weeks |

### P15-D04 — Demotion and kill switch
- Automatic one-level demotion when a class guardrail breaches (revert rate, CFR, escaped defect, policy violation).
- Kill switch: feature flag per class and global, checked by every playbook step and by the green-lane policy; on-call can flip it.
- After a kill, re-promotion restarts at the previous level's dwell time.

## 5. Reference implementation on AWS
- Charter as data: `charter.yaml` in the policy repo → compiled into Cedar context (allowed classes, ceilings) (P09).
- Kill switch: OpenFeature flags served by flagd (definitions versioned in the policy repo, published to S3), read by every Temporal playbook step, Strands agent and the landing evaluator; works when Factory API or Temporal is degraded (ADR-0012).
- Shadow mode: playbooks run with `land=false`; results stored and compared by EngEff jobs.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Chartered classes at target level | 5 by M18 | CFR of lights-out changes ≤ human baseline | Charter registry + P11 |
| Toil hours removed (classes in scope) | ≥ 60% of baseline toil in those classes | Incidents per 1k PRs flat | Time study + P11 |
| Kill-switch drill time to effect | < 2 min | — | Drill logs |
| Demotions per quarter | Tracked, not targeted | — | Charter registry |

## 7. Open questions
1. Which 5 classes carry the most toil hours in our baseline? (Q3)
2. Is A4 deploy allowed for tier-0 services, or capped at A3 there?
3. How do owning teams opt out per repo, and is opt-out visible to leadership?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W1 | Charter v1 approved; kill switch; A0 shadow for dependency upgrade and CVE | VP Eng | FP, SecEng | 50+ shadow runs per class |
| W2 | Dependency upgrade and CVE at A2–A3; flaky tests at A1–A2 | VP Eng | FP, Code Infra | Capacity check passed |
| W3 (12–18 m) | Dependency, CVE, flaky at A4; migrations at A3–A4; bugfix at A3 | VP Eng | FP, SRE | 5 classes at target level |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Kill switch on OpenFeature + flagd |
