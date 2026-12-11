# 03 — Hypotheses and Stress Tests

**Version:** 0.1 · **Owner:** VP Engineering · **Status:** Proposed

Every bet in this blueprint is stated as a falsifiable hypothesis with a kill criterion. Review monthly in the Factory
Business Review; a killed hypothesis forces a decision review in the affected pillar.

| ID | Hypothesis | Strongest counter-argument | Test | Kill / pivot criterion | Pillars |
|---|---|---|---|---|---|
| H1 | A central factory agent outperforms agent islands on land rate and cost | Islands are simpler to own; central agent is a single point of failure | Run central agent and 2 islands on the same 3 work classes for 8 weeks | Central land rate < island land rate +5 pp, or cost/landed change higher | P03, P06 |
| H2 | AI-DLC as plan layer reduces rework vs. ad-hoc prompting | 30-stage ceremony slows teams; engineers route around it | 10 pilot teams: AI-DLC Feature/Classic vs. control; measure rework rate and design-approval time | Rework not ≥15% lower **or** design-approval time >20% worse | P02 |
| H3 | Lights-out is safe for dependency upgrades and CVE patches at A4 | Transitive upgrades break behavior that tests do not cover | Shadow 12 weeks: agent produces PRs, humans land; compare revert rate with human baseline | Revert rate of agent PRs > human baseline, or any Sev1/Sev2 traced to class | P15, P07 |
| H4 | Delivery capacity, not agent quality, becomes the binding constraint within 2 quarters | Our CI is overprovisioned; volume will not grow 2× | Model PR volume at 1.6× (Uber's PR/engineer gain) against queue and CI capacity | Merge queue p90 wait stays < 30 min at 1.6× load without investment | P07 |
| H5 | An internal benchmark changes model choice vs. public leaderboards | Public rankings already agree; benchmark is costly to maintain | Build 300-task benchmark from merged PRs across top 3 languages | Ranking and cost-optimal choice identical to public for 2 consecutive quarters → reduce cadence | P04, ADR-0005 |
| H6 | Risk-gated landing can approve ≥40% of enrolled changes without raising change failure rate | Risk models are gamed or miscalibrated; reviewers lose skill | Enroll 20 services; bot approval for score < threshold; weekly sampling audit of 5% | Change failure rate of green-lane changes > human-approved changes for 4 weeks | P07, P09 |
| H7 | Self-healing CI reduces time-to-green ≥30% without weakening tests | Fixers delete assertions or skip tests to go green | Runbook-driven fixer + verifier agent on 3 monorepos; policy blocks test deletion | Any merged fix that removed or relaxed a test; or <15% time-to-green gain | P06, P08 |
| H8 | Hard budgets with tier approval reduce cost without suppressing valuable work | Engineers self-censor (Uber observed this) | Two cost regimes across comparable orgs; survey + outcome per $ | Agentic PRs/engineer drops >20% with no cost/outcome improvement | P12, P14 |
| H9 | Harness neutrality costs less than it saves | Lowest-common-denominator contracts; duplicated support | Support 3 harnesses on shared contracts for 2 quarters; track parity defects and support load | >25% of factory defects are harness-specific, or support load >2 FTE per harness | P03, ADR-0002 |
| H11 | A Strands-based factory coding agent reaches parity with the best headless harness | Harness CLIs embed years of coding-loop tuning (patching, compaction, caching) | 12-week FactoryBench comparison on write tasks | < 95% of best harness pass rate, or > 110% of its cost per task → write agents fall back to harness CLIs (ADR-0010) | P03, P13 |
| H12 | Self-hosted Temporal stays cheaper than its alternatives at factory scale | Stateful clusters carry hidden on-call and upgrade cost | Track ops FTE and availability for 2 quarters | > 3 FTE or < 99.9% availability → evaluate Temporal Cloud (ADR-0007) | P03 |
| H13 | A split gateway keeps one budget and attribution point | Two proxies drift on tags, limits and policy | W0 spike: LiteLLM behind AgentCore Gateway; weekly reconciliation | Attribution gaps > 2% of spend for 4 weeks (ADR-0009) | P04, P12 |
| H10 | Paper-cut capture produces fixes that generalize | Agents overfit fixes to the observed case | Replay each fixed paper cut plus 3 look-alike cases | <70% look-alike pass rate after fix | P13 |

## Stress test of the central thesis

**Thesis:** *AI-DLC (front half) + Uber-style managed loops (back half) + AWS primitives = a factory we can build in 18 months.*

| Attack | Evidence for the attack | Our answer | Residual risk |
|---|---|---|---|
| "AI-DLC is a developer-session tool; it won't scale to a managed platform." | It runs inside harness sessions; state is files in the repo | We use it for what it is: the plan contract and repo-resident memory. The control plane is ours (ADR-0001) | Medium: headless AI-DLC runs are less mature than interactive runs |
| "Human gates make lights-out impossible." | Gates require a real human message; bypass is a machine-wide flag | Lights-out classes do not use the AI-DLC conductor; they run factory playbooks under policy gates (ADR-0003) | Low, if charter is enforced in policy |
| "Uber's numbers are survivorship; their cycle time got worse." | Median land time doubled; merge queue 3.5 h at peak | We make capacity a gate (ADR-0004) and cycle time the north-star guardrail (P11) | High: this is the most likely failure mode |
| "AWS-native locks us in." | AgentCore APIs are proprietary | Contracts (MCP, AGENTS.md, OTel, Cedar) are portable; factory agents are Strands code; control, build and delivery run on open source (Temporal, Buildkite agents, Argo, flagd) | Low–Medium |
| "Hybrid doubles the operating burden." | Two substrates, Temporal and Argo to run | Agent plane is managed; EKS hosts a bounded set of services; ops budget capped by ADR-0006 revisit trigger | Medium |
| "18 months is too short for 10k+ engineers." | Uber needed a year to move from islands to a central agent | Lights-out targets 5 narrow classes, not the org; adoption runs in parallel (P14) | Medium |
