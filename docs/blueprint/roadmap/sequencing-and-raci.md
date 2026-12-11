# Roadmap — Sequencing, Dependencies and RACI

**Version:** 0.1 · **Owner:** Director Factory Platform · **Status:** Proposed

## The sequence in one line

**Instrument → Shift left → Unblock flow → Gate by risk → Earn autonomy.** Each wave has an exit gate; the next wave is
not funded until the gate passes.

## Waves

| Wave | Window | Theme | Must-have outcomes | Exit gate (all required) |
|---|---|---|---|---|
| **W0 — Foundations** | Months 0–3 | Instrument and pilot | Accounts and EKS clusters per plane; Temporal on Aurora; GitHub Apps per agent; Buildkite agents on EKS; LiteLLM-behind-gateway spike; Baselines frozen (P11); model gateway with attribution (P04); agent principal model (P08); audit pipeline (P09); golden-path devpods (P03); AI-DLC pilot in 10 teams (P02); `factory validate` for top 3 stacks (P06); capacity load model (P07) | Baselines signed off; 100% pilot traffic via gateway; capacity model reviewed |
| **W1 — Shift left & see** | Months 3–6 | Inner and PR loops, telemetry | Strands factory agent kit + H11 parity test; Factory Console (run read model + web app, ADR-0015); flagd kill switch; AI Review v1; Auto-Fix (babysitting); Work Order compiler; Factory API v1; run page; tiers and caps; paper-cut skill; charter v1; A0 shadow for 2 classes | CI failure rate ≤ 25% in enrolled repos; AI Review addressed ≥ 50%; 2 harnesses certified |
| **W2 — Flow & risk** | Months 6–12 | Landing at agent speed | Argo CD + Rollouts for factory changes; submitqueue pilot on one monorepo; Bazel remote execution; Risk score (advisory → enforced); green lane on 20 projects; self-repairing main (revert); managed self-healing CI; Context Graph v1; FactoryBench v1; chargeback; first classes at A2–A3 | Merge queue p90 ≤ 30 min at measured load; H6 test running; green-lane CFR ≤ human |
| **W3 — Autonomy** | Months 12–18 | Lights-out by class | Dependency, CVE, flaky at A4; migrations A3–A4; bugfix A3; green lane on 100+ projects; adversarial rule learning; regression gates; unified Factory API | 5 classes at target level; north-star guardrail (CFR) not worse |

## Critical path and dependencies

```
P11 baselines ─┬─> P04 gateway + attribution ──> P12 caps & showback ──> P12 chargeback
               ├─> P08 agent principal ──> P09 audit pipeline ──> ADR-0003 policy gate ─┐
               ├─> P03 devpods ──> P06 inner loop ──> P06 AI Review / Auto-Fix ─────────┤
               └─> P07 capacity model ──> P07 traffic rules ──> P07 risk score ─────────┼─> P07 green lane ──> P15 A3/A4
P02 AI-DLC pilot ──> P02 Work Order compiler ──> P02 playbooks ─────────────────────────┤
P05 registry ──> P05 Context Graph ──> (feeds P07 risk score blast radius) ──────────────┘
P13 paper cuts ──> P13 FactoryBench ──> P04 benchmark-driven routing
```

**Longest pole:** P07 (capacity + risk score + green lane). It gates every A3/A4 promotion (ADR-0004). Fund Code
Infrastructure in W0, not W2.

## RACI (pillar level)

R = Responsible · A = Accountable · C = Consulted · I = Informed

| Pillar | VP Eng | Factory Platform | DX | Code Validation/CI | Code Infra | SecEng | SRE | ML Platform | FinOps | EngEff | Enablement | Arch & Risk Council | Product teams |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| P01 Operating model | C | **A**/R | R | C | C | C | C | C | C | C | R | I | C |
| P02 Workflow & method | I | R | R | C | I | C | I | I | I | C | C | C | C (Head EngEx **A**) |
| P03 Harness & runtime | I | **A**/R | R | C | C | C | C | C | C | I | I | I | I |
| P04 Model gateway | I | R | C | I | I | C | I | **A**/R | C | I | I | I | I |
| P05 Context & skills | I | R | **A**/R | C | I | C | I | C | I | I | I | C | C |
| P06 Verification loops | I | R | R | **A**/R | C | C | I | C | I | I | I | I | C |
| P07 Landing & capacity | C | C | I | C | **A**/R | C | R | I | I | C | I | C | C |
| P08 Security & identity | I | R | I | I | C | **A**/R | C | I | I | I | I | C | I |
| P09 Governance & audit | C | R | I | I | C | R | C | I | I | R | I | **A** | I |
| P10 Observability | I | R | I | I | I | C | **A**/R | I | C | C | I | I | I |
| P11 Metrics & guardrails | C | R | C | C | C | I | R | I | C | **A**/R | C | C | I |
| P12 FinOps | C | R | I | I | I | I | I | R | **A**/R | C | C | I | C |
| P13 Self-improvement | I | **A**/R | C | R | I | C | I | R | I | C | I | I | I |
| P14 Adoption & change | C | C | R | I | I | I | I | I | I | C | **A**/R | I | R |
| P15 Autonomy charter | **A** | R | I | C | R | R | R | I | I | C | I | C | C |

## Staffing envelope (initial, to validate in W0)

| Team | W0 | W1–W2 | W3 |
|---|---|---|---|
| Factory Platform (hub) | 15 | 30 | 35 |
| Code Infrastructure (factory-dedicated) | 6 | 12 | 12 |
| Code Validation / CI (factory-dedicated) | 4 | 8 | 8 |
| Security Engineering (agent security) | 3 | 5 | 5 |
| ML Platform (gateway, benchmark) | 4 | 6 | 6 |
| Frontier task force | 4 | 8 | 8 |
| EKS platform ops (Temporal, Argo, flagd, Factory Console, LiteLLM) | 3 | 5 | 6 |
| Factory agent kit on Strands (ADR-0010) | 4 | 8 | 8 |
| Champions (20% time) | 10 | 150 | 400+ |

## Funding gates

Each wave review presents: scorecard (P11) with guardrails, hypotheses status (H1–H10), cost per landed change trend,
capacity headroom, open VP questions (Q1–Q20). Any red guardrail without a recovery plan stops the next wave.
