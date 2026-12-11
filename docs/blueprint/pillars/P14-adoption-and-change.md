# P14 — Adoption & Change

| Field | Value |
|---|---|
| Accountable | Head of Engineering Enablement |
| Responsible | Eng. Enablement, Developer Experience, AI Champions network |
| Consulted | People/HR, Communications, Product and Design leadership |
| Status | Proposed |
| Version | 0.1 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | P01, P02, P11, P12 |

## 1. What this pillar decides
How 10k+ engineers, PMs and designers change how they work: champions, playbooks, rituals, role evolution, skill
preservation and communication.

## 2. Signals from the sources
- **Uber:** An AI Champion per team (a product engineer who becomes a forward-deployed factory engineer); monthly 1-hour Champs
  Circle and a monthly open session; 16 playbooks (operating manuals) with step counts and durations; PMs and designers act as
  builders; frontier task force upstreams bespoke factories. Most engineers hand work to Minion each month; 99% AI usage.
- **AI-DLC:** Mob Elaboration and Mob Construction rituals; Workshop profile and facilitator guide; team mode for parallel Unit
  ownership; Bolts replace sprints; practices discovery interviews the team and writes affirmed practices.

## 3. Drivers and constraints
- **Constraint:** No individual productivity ranking from factory telemetry.
- **Driver:** Depth of delegation, not breadth of usage (usage is already near-universal at peers).
- **Driver:** Preserve reviewer and design skills while bots approve a growing share.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P14-D01 | One AI Champion per team, 20% protected time, trained as forward-deployed factory engineer | Proposed | Two-way | High | Champion attrition > 25%/year |
| P14-D02 | Playbook catalog (below) is the unit of enablement; each playbook has an owner, steps, duration and a success metric | Proposed | Two-way | High | — |
| P14-D03 | Ways of working: Bolts and Mob Elaboration for Feature work; sprint ceremonies optional for factory-heavy teams | Experimental | Two-way | Medium | Predictability or DX scores drop |
| P14-D04 | Role evolution: engineer ladders add "factory leverage" competencies; PM/Design gain spec-authoring expectations | Proposed | One-way | Medium | — |
| P14-D05 | Skill preservation: monthly "manual review" rotations and design reviews without AI pre-read for senior ICs | Experimental | Two-way | Low | No measurable skill signal after 2 quarters |

### P14-D02 — Playbook catalog (v0; durations from Uber as reference)

| Playbook | Steps | Reference duration | Owner |
|---|---|---|---|
| Start from a spec (AI-DLC Feature) | 5 | ~4 h | EngEx |
| Hand a ticket to the agent | 3 | ~45 min | DX |
| Fix a bug | 6 | ~1.5 h | DX |
| Review a change (with AI Review) | 6 | ~1 h | Code Validation |
| Respond to an on-call page | 6 | ~10 min | SRE |
| Roll back a change | 5 | ~45 min | Release Eng |
| Migrate or upgrade (campaign) | 6 | ~4 h | Factory Platform |
| Schedule cleanup loops | 6 | ~1.5 h | Factory Platform |
| Create or update a skill | 6 | ~4 h | DX |
| Make it faster or cheaper | 6 | ~3 h | FinOps |
| Turn on pre-publish checks | 3 | ~20 min | Code Validation |
| Understand unfamiliar code | 5 | ~2 h | DX |
| Enroll in the green lane | 4 | ~1 h | Code Infra |

### P14-D04 — Communication principles
State the 18-month intent plainly; publish the autonomy charter; never use factory metrics for individual evaluation;
answer the headcount question explicitly and early (Q20).

## 5. Reference implementation on AWS
Not infrastructure-heavy: playbooks published as skills (Agent Registry) plus docs; enablement analytics from P11 data.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Engineers delegating ≥1 task/month to factory agent | ≥ 70% by month 12 | DX satisfaction ≥ baseline | Factory API + survey |
| Teams with active champion | ≥ 90% | — | Enablement roster |
| Playbook completion time vs. reference | ≤ 1.2× | Escaped defects flat | Audit trail |
| Trust in AI Review (survey) | ≥ 60% favorable | — | DX survey |

## 7. Open questions
1. How is champion time funded and recognized in performance cycles? (Q18)
2. What changes in career ladders, and when are they announced? (Q16)
3. How do we measure reviewer skill atrophy? (Q17)

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Champions for pilot teams; 5 playbooks; Champs Circle launched | Head Enablement | Enablement | 10 champions active |
| W1 | Champions for all teams in first 3 orgs; 10 playbooks | Head Enablement | Enablement, DX | 70% delegation in pilot orgs |
| W2 | Ladder updates; PM/Design spec authoring program | Head Enablement | People, Enablement | Ladders published |
| W3 | Org-wide coverage; skill preservation experiments evaluated | Head Enablement | Enablement | ≥ 90% teams with champion |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
