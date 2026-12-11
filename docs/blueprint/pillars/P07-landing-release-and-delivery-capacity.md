# P07 — Landing, Release & Delivery Capacity

| Field | Value |
|---|---|
| Accountable | Director, Code Infrastructure |
| Responsible | Code Infrastructure (SCM, merge queue), Release Engineering, SRE |
| Consulted | Factory Platform, Security Engineering, Architecture Council |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0003, ADR-0004, P06, P09, P15 |

## 1. What this pillar decides
How a verified change gets approved, merged and deployed at agent-speed volume: risk scoring, the green lane,
the merge queue, self-repairing main, progressive delivery, and the capacity model that protects cycle time.

## 2. Signals from the sources
- **Uber — approval loop:** Risk-Gated Landing gives low-risk changes a bot approval stamp valid only for that commit; checks
  re-run just before approval (no high-risk AI Review findings, CI build/lint/tests, clean security scan, low risk score and
  blast radius, enrolled team-policy paths); high-risk → human-only path; ~100 projects, ~40% of their changes via green lane;
  teams wanted the riskiest changes flagged and the rest approved; verdict expected in minutes.
- **Uber — merge loop:** Self-Repairing Main (repair or revert promoted once intervening commits are green); at peak, very
  large PRs wait; quick checks on PRs, full checks on main in batches; deploy only from verified main; submit queue open source
  (`uber/submitqueue`). Strain: merge queue 10 min → 3.5 h at peak, CI jobs 2×, median land time 2×.
- **AI-DLC:** Operation phase stages (deployment pipeline, environment provisioning, deployment execution, observability,
  performance validation, incident response, feedback) produce plans and artefacts; it does not run the merge queue.

## 3. Drivers and constraints
- **Constraint:** Deploy only from verified main.
- **Constraint:** A bot approval is bound to one commit SHA and one policy version.
- **Driver:** Lead time for changes and median land time (north-star guardrail).
- **Driver:** Reviewer attention spent only where risk is.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P07-D01 | Risk score v1 = explainable model over change features + Context Graph blast radius | Proposed | One-way | Medium | Green-lane CFR > human baseline 4 weeks |
| P07-D02 | Green lane: opt-in per project, policy-gated (ADR-0003), commit-bound, re-checked at approval | Proposed | One-way | Medium | Same as D01 |
| P07-D03 | Merge queue with priority classes, peak traffic shaping and batched main verification | Proposed | Two-way | High | Queue p90 > 30 min |
| P07-D04 | Self-repairing main: auto-revert first, auto-repair second, within 15 minutes of red main | Proposed | Two-way | Medium | False revert rate > 2% |
| P07-D05 | Progressive delivery for all factory-landed changes: canary + automated rollback on SLO burn | Proposed | One-way | High | — |
| P07-D06 | Capacity model and gate per autonomy step (ADR-0004) | Proposed | One-way | High | — |
| P07-D07 | Merge queue by topology: GitHub native queue everywhere; `submitqueue` pilot on one monorepo in W2 (ADR-0008) | Proposed | Two-way | Medium | Pilot shows ≥ 30% land-time gain → adopt for monorepos |
| P07-D08 | Delivery on Argo CD (pull) + Argo Rollouts canaries; factory holds no prod deploy credentials (ADR-0012) | Proposed | One-way | High | Rollback rate > 0.6% |

### P07-D01 — Risk score v1 features

| Feature group | Examples | Source |
|---|---|---|
| Size and shape | lines/files changed, generated vs. hand-written, new dependencies | SCM diff |
| Location | paths touched vs. forbidden/sensitive paths, API contracts, schemas, auth, money | `.factory/factory.yaml`, Context Graph |
| Blast radius | downstream services, call volume, tier-0 dependents | Context Graph |
| Evidence | test delta on changed lines, mutation score, AI Review max severity, security scan | P06 |
| History | revert rate of path in 90 days, incidents linked to path, author/agent land rate for class | SCM + incidents |
| Change class | work class and autonomy level | Work Order |

Output: score 0–100 plus top-3 reasons shown to humans. Start as weighted rules; move to a learned model only after 6 months
of labeled outcomes. Model and weights are versioned and audited (P09).

### P07-D03 — Merge queue traffic rules
1. Priority: human hotfix > human change > agent change > scheduled loop change.
2. PRs above size threshold defer to off-peak automatically.
3. PR-level: quick checks only; main-level: full checks in batches with bisect on failure.
4. Agent loops (cleanup, upgrades) run in scheduled windows with per-repo concurrency caps.
5. Stale branch reaper for agent branches older than 7 days with no activity.

## 5. Reference implementation on AWS
- **Risk service:** Lambda/ECS service reading diff, Work Order and Context Graph (MCP); writes score + reasons to the PR.
- **Policy gate:** Cedar policy evaluated by an in-house evaluator (open-source Cedar library) in the landing Temporal workflow, same policy set as AgentCore Policy; approval event signed by the green-lane principal.
- **Merge queue:** GitHub merge queue; `submitqueue` (Go, Apache-2.0) piloted on EKS for one monorepo; Bazel-batched main verification on Buildkite (ADR-0008, ADR-0011).
- **Delivery:** Argo CD per workload account syncing GitOps repos; Argo Rollouts canaries with analysis on CloudWatch and Managed Prometheus; automatic rollback; AWS DevOps Agent assists investigation (ADR-0012).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Share of enrolled changes via green lane | ≥ 40% | Green-lane CFR ≤ human CFR | SCM + incidents |
| Merge queue wait p90 (peak) | ≤ 30 min | — | Queue metrics |
| Median PR land time | ≤ baseline +10% | — | SCM |
| Land-to-deploy time | −18% | Rollback rate ≤ 0.6% (not +4% relative) | Delivery pipeline |
| Red-main duration p90 | ≤ 15 min | False revert rate ≤ 2% | CI |

## 7. Open questions
1. Which features are we allowed to use for risk (author history raises fairness concerns)? (Q10)
2. Do we adopt `submitqueue` or stay on SCM-native queues?
3. What is the sampling rate for human audit of green-lane approvals after the first quarter?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Capacity baseline and load model at 1.6× and 2× PR volume; traffic rules 1–5 | Dir. CI | Code Infra | Model reviewed by VP |
| W1 | Risk score v1 (rules) in advisory mode on all PRs | Dir. CI | Code Infra, FP | Score shown on 100% PRs |
| W2 | Green lane on 20 projects; self-repairing main (revert) | Dir. CI | Code Infra | H6 test running |
| W3 | Green lane on 100+ projects; auto-repair; canary + auto-rollback for all factory changes | Dir. CI | Code Infra, SRE | ≥ 40% green-lane share |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D06 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | D07, D08 added |
