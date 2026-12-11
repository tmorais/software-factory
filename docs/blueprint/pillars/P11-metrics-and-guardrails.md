# P11 — Metrics & Guardrails

| Field | Value |
|---|---|
| Accountable | Head of Engineering Effectiveness |
| Responsible | Eng. Effectiveness (data), Factory Platform, SRE |
| Consulted | VP Engineering staff, Finance, People |
| Status | Proposed |
| Version | 0.1 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0004, P07, P10, P12 |

## 1. What this pillar decides
The measurement system for the factory: north star, phase-level success metrics paired with guardrails, DORA extended
with AI-native indicators, SPACE/DX perception metrics, and the review cadence.

## 2. Signals from the sources
- **Uber:** Each phase pairs a success metric with a guardrail that must not worsen (illustrative data):
  Plan — design approval time / approval rate; Build — agentic PRs per engineer / revert rate ("not a win yet" when guardrail
  at risk); Verify — review-to-close time / standard checks skipped; Release — land-to-deploy time / rollback rate; Observe —
  time to mitigate / pages per on-call hour. Outcome metrics reported: adoption, cost per session, AI fingerprint share,
  PRs/engineer, Minion share and land rate, addressed review comments, incidents per thousand PRs, revert share.
- **AI-DLC:** Audit and state give stage durations, gate decisions, overrides and correction counts per intent.

## 3. Drivers and constraints
- **Constraint:** No metric is used for individual performance evaluation (protects honest telemetry and adoption).
- **Driver:** Flow over activity; outcomes over output.
- **Driver:** Every success metric has a guardrail (tenet 5).

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P11-D01 | North star: **lead time from approved plan to production** for factory work, with change failure rate as paired guardrail | Proposed | Two-way | Medium | Leadership chooses a different unit of value (Q1) |
| P11-D02 | Phase scorecard of success/guardrail pairs (table below); a red guardrail blocks "win" claims | Proposed | Two-way | High | — |
| P11-D03 | DORA extended with AI-native indicators, split by origin (human / assisted / agent / lights-out) | Proposed | Two-way | High | — |
| P11-D04 | SPACE/DX quarterly survey with fixed core items; trust-in-AI and cognitive-load items added | Proposed | Two-way | High | — |
| P11-D05 | Monthly Factory Business Review; quarterly pillar review against fitness functions | Proposed | Two-way | High | — |

### P11-D02 — Phase scorecard (initial targets, calibrate in W0)

| Phase | Success metric | Target | Guardrail (must not worsen) | Limit |
|---|---|---|---|---|
| Plan | Design approval time | −15% | Design approval rate | ≥ 90%, ≤ −2 pp |
| Build | Agentic PRs per engineer | +30% | Revert rate | ≤ baseline +10% relative |
| Verify | Review-to-close time | −22% | Standard checks skipped | ≤ 1.5% |
| Land | Median PR land time | ≤ baseline | Merge queue p90 wait | ≤ 30 min |
| Release | Land-to-deploy time | −18% | Rollback rate | ≤ 0.6% |
| Observe | Time to mitigate | −13% | Pages per on-call hour | flat |
| Economics | Cost per landed change | −20% | Land rate | not lower |

### P11-D03 — DORA + AI-native indicators

| Family | Metric | Split by origin |
|---|---|---|
| DORA | Deployment frequency, lead time for changes, change failure rate, failed deployment recovery time, rework rate | ✔ |
| Autonomy | Agent-originated PR share; agent land rate; autonomy rate per work class (A-level reached); human-touch minutes per landed change | ✔ |
| Quality | Incidents per 1k PRs; revert share; escaped defects per class; AI Review addressed rate | ✔ |
| Flow | Merge queue wait; CI queue wait; time-to-green; stale branches | — |
| Economics | Cost per landed change; tokens per landed change; budget utilization | ✔ |
| Learning | Paper cuts filed/fixed; rule replay catch rate; benchmark score trend | — |

### P11-D04 — SPACE/DX survey core
Satisfaction with the factory; perceived productivity; trust in AI Review and green lane; cognitive load; time in flow;
willingness to delegate (Uber: most engineers hand work to Minion monthly); budget friction (self-censorship check, Q19).

## 5. Reference implementation on AWS
Audit lake (P09) + SCM/CI/incident exports → S3 → Glue → Athena; QuickSight scorecards; metric definitions as code
(versioned SQL) reviewed like any other change.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Metrics with versioned definitions | 100% of scorecard | — | Metrics repo |
| Scorecard freshness | Daily | — | Pipeline |
| Survey response rate | ≥ 40% | — | Survey tool |

## 7. Open questions
1. What is the unit of value leadership commits to? (Q1)
2. How do we detect AI-origin reliably across harnesses (fingerprinting vs. principal attribution)?
3. Which baselines are frozen for the 18-month comparison, and when?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Baselines frozen; scorecard v0; first DX survey | Head EngEff | EngEff | Baselines signed off by VP |
| W1 | Origin split across DORA; Factory Business Review monthly | Head EngEff | EngEff, FP | 2 reviews held |
| W2 | Autonomy and economics families live | Head EngEff | EngEff, FIN | Cost per landed change reported |
| W3 | Pillar fitness functions automated | Head EngEff | EngEff | All 15 pillars report automatically |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
