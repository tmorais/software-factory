# P13 — Self-Improvement Loops

| Field | Value |
|---|---|
| Accountable | Director, Factory Platform |
| Responsible | Factory Platform, ML Platform, Code Validation |
| Consulted | Developer Experience, Security Engineering |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0005, P05, P06, P10 |

## 1. What this pillar decides
How the factory improves itself: capturing friction, learning review rules from bugs, benchmarking models and harness
defaults on our code, and detecting regressions in skills and rules.

## 2. Signals from the sources
- **Uber — three loops:**
  1. *Paper cuts:* ~200/week logged by agents via a `log-papercut` skill; grouped into defects; triage skill routes to owner;
     fix goes through normal CI/review; verified by replay (example: 0/3 → 3/3). Lesson: agents overfit fixes; review for the general rule.
  2. *Review rules that learn from bugs:* `/ureview:bootstrap` mines review history into conventions (linter rule, checklist item
     or do-not-flag entry) as a draft PR. Self-updating rules (beta): a generator makes one small edit and sees only what failed,
     never the fix; an adversary attacks blind, strips incident pointers and tests look-alikes; 2× more past incidents caught on
     replay; draft PR merged by a person; up to 3 rounds weekly; $5 cap per run.
  3. *UberBench:* see ADR-0005.
  Status: paper cuts in use; review rules beta; UberBench model picking in use; run traces in progress; costly-run fix
  suggestions and skill/rule regression detection not yet.
- **AI-DLC:** Learning loop: per-stage `memory.md` diary (interpretations, deviations, trade-offs, open questions); after a
  human correction the agent asks once whether to keep it (project or team); kept rules go to `project.md`/`team.md`.
- **AWS:** AgentCore Evaluations (on-demand, online, batch; insights and failure analysis), Optimization (recommendations, A/B
  on live traffic).

## 3. Drivers and constraints
- **Constraint:** No self-modification reaches production without a human-merged PR (rules, skills, policies, prompts).
- **Driver:** Generalization over case-fitting.
- **Driver:** Cost-capped loops.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P13-D01 | Paper-cut skill in every certified harness; auto-grouping and routing to owner queues | Proposed | Two-way | High | Noise > 50% of filed items |
| P13-D02 | Two-tier rule learning: AI-DLC captures human corrections (team/project); adversarial replay promotes org-wide rules | Proposed | Two-way | Medium | Replay catch rate does not improve in 2 quarters |
| P13-D03 | Every fix to a paper cut or rule is verified on the original case plus ≥3 look-alikes | Proposed | Two-way | High | — |
| P13-D04 | FactoryBench (ADR-0005) also benchmarks harness defaults, skills and prompts, not only models | Proposed | Two-way | Medium | — |
| P13-D05 | Regression gate: changes to skills, rules or harness defaults must not lower replay or benchmark scores | Proposed | Two-way | Medium | Gate blocks > 20% of legitimate changes |

### P13-D02 — Rule promotion path

```
human correction (AI-DLC learning loop) ──> team.md / project.md          [team scope, immediate]
        │
incident / revert / escaped defect ──> bug DB ──> generator (sees failure only)
                                                   ↕ up to 3 rounds, $5 cap
                                                adversary (blind; strips pointers; look-alikes)
                                                   │
                                     replay on past incidents ≥ threshold?
                                                   │ yes
                                     draft PR to global review skill ──> human merge ──> registry
```

## 5. Reference implementation on AWS
- Paper cuts: skill → Factory API → DynamoDB → grouping job (Bedrock embeddings) → issue tracker routing.
- Rule learning: Temporal weekly schedule; generator/adversary are Strands agents on AgentCore Runtime; replay harness on Buildkite.
- Benchmarks: AgentCore Evaluations batch runs; results to S3 + Athena; routing updates to gateway via IaC (P04).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Paper cuts fixed / filed (90-day) | ≥ 50% | Look-alike pass ≥ 70% | Issue tracker + replay |
| Past incidents caught on replay by review rules | 2× baseline in 2 quarters | False-positive comments not +20% | Replay harness |
| Skill/rule regressions reaching production | ↓ 80% | — | Incidents |
| Benchmark refresh cadence | Monthly | — | Evaluations |

## 7. Open questions
1. Who owns triage quality for auto-filed paper cuts — the factory or each owner team?
2. What replay threshold promotes a rule org-wide?
3. How do we avoid benchmark contamination as models train on public code that includes our open-source repos?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W1 | Paper-cut skill + routing; AI-DLC learning loop on in pilots | Dir. FP | FP | 100+ paper cuts/week routed |
| W2 | FactoryBench v1; replay harness; review-rule bootstrap from history | Dir. FP | MLP, CV | First rules promoted |
| W3 | Adversarial rule loop; regression gate for skills/rules/defaults | Dir. FP | FP, CV | Gate live on registry |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Loops on Temporal, Strands, Buildkite |
