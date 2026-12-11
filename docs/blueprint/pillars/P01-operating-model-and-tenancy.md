# P01 — Operating Model & Tenancy

| Field | Value |
|---|---|
| Accountable | Director, Factory Platform |
| Responsible | Factory Platform, Developer Experience, Eng. Enablement |
| Consulted | Product Eng leadership, Finance, HR/People |
| Status | Proposed |
| Version | 0.3 |
| Last reviewed | 2026-12-11 |
| Next review | 2027-03-10 |
| Related | P02, P12, P14, ADR-0001 |

## 1. What this pillar decides
Who owns what in the factory: the tenancy boundary between product teams and the platform, the org design that builds
the factory, and how the factory is run as a product. It does not decide *how* agents verify or land (P06, P07).

## 2. Signals from the sources
- **Uber:** Teams supply the *why and what* (team context, memory, meetings/chats, instructions file, review rules, team
  skills, validation config, projects, token budget, feature specs). The factory owns the *how* (planning, building,
  verifying) as managed infrastructure. Factory engineers build blocks; builder teams (DevEx, code validation, client
  platform, code infra, service platform, eng security, ML platform, edge gateway) contribute; product engineers, PMs and
  designers build on the factory with specs and config; a frontier task force builds bespoke factories and upstreams
  what works. Long-term: one Factory Platform API and UI.
- **AI-DLC:** *Spaces* (one team's world of intents, knowledge and practices) and *intents* (one lifecycle run). Two
  configuration axes: framework-authored vs. team-authored, loaded continuously vs. per-workflow artefact.
- **AWS:** AgentCore resource-based policies and Organizations resource control policies give per-tenant boundaries.

## 3. Drivers and constraints
- **Constraint:** Tenants must never need to operate agent infrastructure.
- **Constraint:** Factory config lives with code (reviewable, versioned).
- **Driver:** Time-to-first-value for a new team (target: < 1 day to first factory PR).
- **Driver:** Platform leverage — one platform change benefits every tenant.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P01-D01 | Three-level tenancy: Org → Team (= AI-DLC space) → Project (= repo/service) | Proposed | One-way | High | Monorepo with >50 teams per repo breaks the mapping |
| P01-D02 | Tenant-owned config is a fixed file set in repo (`.factory/` + AGENTS.md + AI-DLC `memory/`) | Proposed | Two-way | High | >20% of tenants request out-of-repo config |
| P01-D03 | Factory runs as an internal product with SLOs, roadmap and monthly business review | Proposed | Two-way | High | — |
| P01-D04 | Hub-and-spoke org: Factory Platform (hub), builder teams (spokes), frontier task force | Proposed | Two-way | Medium | Builder-team contributions < 30% of factory changes after 2 quarters |
| P01-D05 | Platform interface: Factory API first, UI second; CLI and harness are clients | Proposed | One-way | Medium | — |

### P01-D01 — Tenancy model
- **Options:** A. Team-only · B. Org → Team → Project · C. Per-repo only.
- **Choice:** B. Team maps 1:1 to an AI-DLC space; project maps to repo or service in a monorepo.
- **Why:** Budgets and rules are team-scoped; validation and code knowledge are project-scoped; policy is org-scoped.
- **Consequences:** Every Work Order, audit event and cost line carries `{org, team, project}`. Cross-team changes get an
  owning team plus consulted teams.

### P01-D02 — Tenant config file set

```
repo/
├── AGENTS.md                         # instructions (harness-neutral)
├── .factory/
│   ├── factory.yaml                  # tenant id, work classes enabled, autonomy overrides (≤ charter), budget tier
│   ├── validation.yaml               # inner-loop commands per language/path (feeds `factory validate`)
│   ├── review-rules/                 # team review skills and checklists
│   └── playbooks/                    # optional team-specific playbooks
└── aidlc/spaces/<team>/memory/       # org.md, team.md, project.md, phases/*.md (AI-DLC rule chain)
```

- **Why:** Mirrors Uber's "factory config kept with code" and AI-DLC's space memory without inventing a second rules system.
- **Consequences:** Config changes go through normal code review; the factory validates schema in the inner loop.

### P01-D04 — Who builds the factory

| Role | Builds | Size (initial) |
|---|---|---|
| Factory Platform (hub) | Control plane, Work Order, loops orchestration, Factory API | 25–35 engineers |
| Builder teams (spokes) | CI/merge queue, code validation, security, ML platform, SRE, client/service platforms | Existing teams, 10–20% capacity committed |
| Frontier task force | Bespoke factories for hardest domains; upstream what works | 6–10 engineers, rotating |
| AI Champions | Forward-deployed factory engineers inside product teams | 1 per team, 20% time |

## 5. Reference implementation on AWS
- **Tenant registry:** DynamoDB table (`tenant`, `team`, `project`, budget tier, enabled classes, autonomy overrides).
- **Isolation:** AWS Organizations OU per environment; AgentCore resource-based policies and resource control policies per
  tenant scope; KMS keys per org for memory and artefacts.
- **Factory API:** Go service on EKS (`factory-control`) behind API Gateway; events on EventBridge (`work_order.created`, `land.approved`, …).
- **Factory UI:** the Factory Console, one web app for both profiles over the Factory API `/v1` read model (Work Orders,
  run pages, scorecards, charter); no Backstage ([ADR-0015](../decisions/ADR-0015-factory-console-and-run-read-model.md)).

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Time from onboarding to first factory PR | < 1 day | Onboarding defects per tenant ≤ 2 | Factory API events |
| Tenants with valid `.factory/` config | 80% of active repos by month 12 | — | Config scanner |
| Builder-team share of factory changes | ≥ 30% | Platform incident rate flat | SCM analytics |
| Factory internal NPS (engineers) | ≥ +30 | — | Quarterly survey |

## 7. Open questions
1. How do monorepo projects map to teams when ownership is path-based? (CODEOWNERS as source of truth?)
2. What capacity share do builder teams commit, and who arbitrates conflicts with their own roadmaps? (Q4)
3. Does the frontier task force report to the hub or to the VP directly?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 (0–3 m) | Tenant registry, `.factory/` schema v0, hub team staffed | Dir. FP | FP | 10 pilot tenants onboarded |
| W1 (3–6 m) | Factory API v1 (Work Orders, runs, budgets) | Dir. FP | FP | Harnesses and CI use API, not ad-hoc scripts |
| W2 (6–12 m) | Builder-team contribution model; Factory UI v1 | Dir. FP | FP + spokes | ≥ 30% spoke contributions |
| W3 (12–18 m) | Unified Factory Platform API across loops | Dir. FP | FP | All loops addressable via API |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Factory API on EKS; Backstage UI |
| 0.3 | 2026-12-11 | Factory UI is the Factory Console web app, not Backstage (ADR-0015) | Factory UI |
