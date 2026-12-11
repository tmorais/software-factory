# P12 — FinOps & Token Economics

| Field | Value |
|---|---|
| Accountable | Head of FinOps |
| Responsible | FinOps, ML Platform, Factory Platform |
| Consulted | Finance, VP Engineering staff, Eng. Enablement |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0005, P04, P11, P14 |

## 1. What this pillar decides
How factory spend (models, runtimes, CI) is budgeted, attributed, approved and capped; and how budget design avoids
suppressing valuable work.

## 2. Signals from the sources
- **Uber:** Interactive tiers $/$$/$$$; managed mode picks best value; budgets enforced at Model Gateway; tier-up needs manager
  approval; separate experimentation budget for top models; circuit breaker for runaway sessions; ~50% lower cost per session on
  the same model via harness tactics (code-mode tool calls, self-compacting context, longer cache lifetime, defaults). Cultural
  side effect: some engineers hold back good work rather than ask for budget. Self-updating rules capped at $5 per run; review
  harness fixed at 8 minutes.
- **AWS:** AgentCore Gateway rate limits on tokens per caller/tool/model; AgentCore Observability fleet cost (preview); AWS FinOps
  Agent (frontier agent for cost monitoring and optimization); Cost and Usage Reports with tags.

## 3. Drivers and constraints
- **Constraint:** 100% of spend attributable to `{org, team, project, work_class, work_order}`.
- **Constraint:** No session can exceed its hard cap without an explicit, logged decision.
- **Driver:** Cost per landed change, not cost per token.
- **Driver:** Budget friction must not reduce high-value delegation (H8).

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P12-D01 | Unit economics metric: fully loaded cost per landed change (models + runtime + CI), per class | Proposed | Two-way | High | — |
| P12-D02 | Budgets at team level (showback in W0–W1, chargeback from W2); individuals have soft limits only | Proposed | Two-way | Medium | H8 killed |
| P12-D03 | Per-run hard caps by class (time + $), enforced at gateway; circuit breaker on loop detection | Proposed | Two-way | High | — |
| P12-D04 | Central experimentation pool, not charged to teams | Proposed | Two-way | High | — |
| P12-D05 | "Budget-free" lane for chartered lights-out classes, funded centrally, capped by platform | Experimental | Two-way | Medium | Central pool overruns 2 months |

### P12-D03 — Per-run caps (initial)

| Run type | Time cap | Cost cap | On breach |
|---|---|---|---|
| AI Review | 8 min | $1.50 | Submit findings so far |
| Auto-Fix attempt | 20 min | $5 | Hand to human with trace |
| Dependency upgrade / CVE | 45 min | $10 | Park Work Order, alert owner |
| Bugfix (A2–A3) | 90 min | $25 | Ask requester to approve extension |
| Self-improvement loop (rules) | 3 rounds/week | $5 per run | Stop; draft PR with partial result |
| Interactive $$$ session | — | Team tier budget | Manager approval to continue |

### P12-D05 — Why a budget-free lane
Uber observed engineers holding back work rather than ask for budget. Toil classes are where autonomy pays most; charging
teams for them discourages exactly the work we want automated. The platform owns that cost and its optimization.

## 5. Reference implementation on AWS
- Tags propagated from Work Order to AgentCore sessions, Bedrock calls (via gateway attribution), LiteLLM virtual keys, Buildkite jobs (EKS pod labels → split cost allocation).
- Gateway token rate limits per tenant; Lambda budget enforcer reading CUR + fleet cost; alerts via EventBridge.
- QuickSight cost dashboards; AWS FinOps Agent for anomaly investigation.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Spend attributed to Work Order | ≥ 98% | — | CUR + gateway logs |
| Cost per landed change (factory classes) | −20% in 2 quarters | Land rate not lower | P11 |
| Runaway sessions (> 3× class median cost) | < 0.5% | — | Gateway |
| Survey: "I held back work because of budget" | < 10% of respondents | — | DX survey |

## 7. Open questions
1. What is the baseline fully loaded cost per landed change today? (Q2)
2. Showback-to-chargeback timing: does chargeback distort adoption in W2?
3. Who funds the budget-free lane after month 18?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Attribution tags end-to-end; baseline cost per landed change | Head FinOps | FIN, MLP | Baseline signed off |
| W1 | Showback dashboards; per-run caps; experimentation pool | Head FinOps | FIN, FP | Caps enforced in gateway |
| W2 | Chargeback for interactive tiers; budget-free lane for chartered classes | Head FinOps | FIN | H8 test running |
| W3 | Cost-per-outcome reporting by product area | Head FinOps | FIN, EngEff | Used in planning cycle |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Attribution across LiteLLM and Buildkite |
