# P02 — Workflow & Method (AI-DLC)

| Field | Value |
|---|---|
| Accountable | Head of Engineering Excellence |
| Responsible | Factory Platform (adapter), Developer Experience, Product Ops |
| Consulted | Architecture Council, PM and Design leadership |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0001, ADR-0003, P01, P15 |

## 1. What this pillar decides
How intent becomes an approved, executable plan; which AI-DLC workflow profile each work class uses; how AI-DLC phases
coexist with factory loops; and how AI-DLC is versioned and extended across the org.

## 2. Signals from the sources
- **AI-DLC:** 5 phases (Initialization, Ideation, Inception, Construction, Operation), 33 stages, verification gates at
  phase boundaries, 11 profiles (Classic, Express, Feature, Enterprise, MVP, PoC, Bugfix, Refactor, Infrastructure,
  Security patch, Workshop) plus an adaptive composer. Construction iterates per Unit (unit-major or stage-major),
  with optional swarm execution in worktrees and team mode where each person claims a Unit. Mob Elaboration and Mob
  Construction are the human rituals. Bolts (hours to days) replace sprints; Units of Work replace epics.
- **Uber:** Playbooks of 3–6 steps with durations from 10 minutes (on-call page) to 4 hours (spec, migration, skill).
  "Start from a spec" and "Spec to Android and iOS PRs" are first-class plays. Plan-phase metric: design approval time,
  guardrail: design approval rate.

## 3. Drivers and constraints
- **Constraint:** Human approval for any plan that changes product behavior, public contracts or architecture.
- **Driver:** Minimize ceremony per unit of risk — ceremony must scale with blast radius, not with habit.
- **Driver:** Plan artefacts must be machine-consumable by the factory (Work Order).

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P02-D01 | AI-DLC is the org's plan method; plan output compiles into a Work Order | Proposed | One-way | High | H2 killed |
| P02-D02 | Work class → AI-DLC profile mapping (table below) is the default; teams may raise, not lower, ceremony | Proposed | Two-way | Medium | Rework or design-approval metrics red for a class |
| P02-D03 | Chartered lights-out classes run as factory playbooks, not via the AI-DLC conductor | Proposed | One-way | Medium | AI-DLC adds class-scoped policy gates natively |
| P02-D04 | Org distribution: pinned AI-DLC version per quarter, org plugin for company stages/sensors | Proposed | Two-way | High | Upstream release cadence breaks contract tests twice in a quarter |
| P02-D05 | Mob Elaboration is mandatory for Feature/Enterprise intents above a size threshold | Experimental | Two-way | Medium | Design approval time worsens >20% |

### P02-D02 — Work class → profile mapping

| Work class | AI-DLC profile | Human gates | Playbook (Uber analogue) | Target autonomy (P15) |
|---|---|---|---|---|
| New product feature | `feature` | All stage gates; Mob Elaboration | Start from a spec | A1–A2 |
| Regulated / high-risk feature | `enterprise` | All gates, comprehensive depth | Start from a spec | A1 |
| First increment / MVP | `mvp` | Ideation + Inception gates | Start from a spec | A1–A2 |
| Feasibility spike | `poc` | Minimal | Run an experiment | A2 |
| Known-requirements change | `express` | Requirements + code gates | Hand a ticket to the agent | A2 |
| Reproducible bug | `bugfix` → playbook at A3+ | Plan approval until chartered | Fix a bug | A3–A4 |
| Behavior-preserving refactor | `refactor` | Plan approval | Make it faster or cheaper | A2–A3 |
| Infra / IaC change | `infra` | All gates | Deploy code | A1–A2 |
| CVE patch | `security-patch` → playbook at A3+ | Plan approval until chartered | Migrate or upgrade | A4 |
| Dependency upgrade | playbook | None at A4 (policy gate) | Migrate or upgrade | A4 |
| Codemod migration | playbook (plan via `refactor` once per campaign) | Campaign plan only | Migrate or upgrade | A3–A4 |
| Flaky test repair | playbook | None at A4 (policy gate) | Schedule cleanup loops | A4 |

### P02-D03 — Playbooks vs. conductor
- **Options:** A. Force all work through AI-DLC · B. Bypass flag in factory runtimes · C. Playbooks for chartered classes.
- **Choice:** C. Playbooks are Temporal workflows (ADR-0007) that reuse AI-DLC assets: space memory (rules),
  codekb (repo knowledge), sensors (deterministic checks) and the audit event taxonomy.
- **Why:** Keeps the human-presence guarantee intact where it matters (ADR-0003) and avoids 30-stage ceremony for a version bump.
- **Consequences:** Two execution paths to maintain; both emit the same audit schema.

### P02-D04 — Org distribution of AI-DLC
- Pin one AI-DLC minor version per quarter in a golden config; `aidlc doctor` runs in the inner loop.
- Company additions ship as an **AI-DLC plugin** (stages, sensors, knowledge) — never by editing framework files
  (`org.md` is framework-authored; company practices go to `team.md` / `project.md` or the plugin).
- Contract tests verify that AI-DLC record dirs still compile into Work Orders before each version bump.

## 5. Reference implementation on AWS
- **Interactive:** engineers run `/aidlc <profile>` in any certified harness; models via Bedrock behind AgentCore Gateway.
- **Headless:** AI-DLC runs inside factory runtimes (P03) for Inception-only flows (e.g., spec → units for a migration campaign).
- **Compiler:** Work Order service (EKS) reads `aidlc/spaces/<space>/intents/<record>/` on merge of an approved plan and emits a Work Order to EventBridge.
- **Playbooks:** Temporal workflows, one per chartered class, versioned in the factory repo; agents are Strands agents (ADR-0010).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Design approval time (Plan) | −15% vs. baseline | Design approval rate ≥ 90%, not −2 pp | AI-DLC audit + Work Orders |
| Rework rate (changes re-opened within 30 days) | −15% for AI-DLC-planned work | — | SCM + issue tracker |
| Share of Feature intents with valid Work Order | ≥ 90% | — | Compiler |
| Median ceremony time per class | ≤ playbook budget (Uber: 45 min–4 h) | Escaped defects flat | Audit trail |

## 7. Open questions
1. Do PMs and designers run Ideation stages themselves (AI-DLC product and design agents), or only engineers?
2. What size threshold triggers mandatory Mob Elaboration?
3. How do cross-team intents work when Units belong to different spaces? (AI-DLC team mode is per repo.)

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | AI-DLC pilot in 10 teams (Feature, Bugfix, Express); baseline metrics | Head EngEx | DX | H2 test running |
| W1 | Work Order compiler; org plugin v1; pinned version policy | Head EngEx | FP | 90% Feature intents compile |
| W2 | Playbooks for dependency upgrade, CVE, flaky test | Dir. FP | FP | Playbooks in shadow for 3 classes |
| W3 | Playbooks for migration campaigns and bugfix | Dir. FP | FP | 5 chartered classes in production |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Playbooks on Temporal |
