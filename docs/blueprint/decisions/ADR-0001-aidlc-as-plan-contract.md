# ADR-0001 — AI-DLC is the plan contract, not the factory runtime

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way (Council approval) — it fixes the boundary between method and platform |
| Date | 2026-12-10 |
| Deciders | VP Engineering, Dir. Factory Platform, Head of Engineering Excellence, Chief Architect |
| Pillars affected | P02, P03, P06, P09 |
| Revisit trigger | AI-DLC ships a headless/server control plane with multi-tenant scheduling; or H2 is killed |

## Context
- AI-DLC runs inside a harness session. It has 5 phases, 33 stages, 14 agents, 11 profiles, human gates, sensors,
  a learning loop and a 145-event audit trail. State lives in the repo (`aidlc/spaces/<space>/intents/<record>/`).
- Uber's factory is a managed platform: durable workflows, tenancy, five verification loops, risk-gated landing,
  budgets, benchmark. Uber's guidance is "think in loops, not phases."
- At BigTech scale we need a control plane that schedules thousands of concurrent runs, enforces budgets and policy,
  and reports fleet metrics. AI-DLC does not try to be that.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** the control plane runs on AWS primitives in the `aws` profile only; the same Work Order contract runs on Docker and open source in `local`, with no AWS account.

We will use AI-DLC as the **method and plan-contract layer** (intent → approved plan, repo-resident rules, knowledge and
audit evidence) and build the **factory control plane** (scheduling, loops, landing, budgets, telemetry) on AWS
primitives. The two meet at a versioned **Work Order**.

## The Work Order (v0 sketch)

```yaml
work_order:
  id: wo-2026-000123
  tenant: {org: payments, team: ledger, project: settlement-svc}
  work_class: feature | bugfix | dependency-upgrade | cve-patch | migration | flaky-test | refactor
  autonomy_level: A0..A4            # from P15 charter, resolved per class × repo
  intent_ref: aidlc/spaces/ledger/intents/261210-settlement-retry/   # AI-DLC record dir (optional for A3+ classes)
  plan:
    units: [...]                    # from AI-DLC units-generation
    contracts: [...]                # from contract-design
    verification_command: "make verify"   # receipt-bound in AI-DLC delivery planning
  policy:
    risk_ceiling: low|medium|high
    forbidden_paths: [...]
    budget: {tier: $$, max_usd: 40}
  evidence:
    audit_shards: [...]             # AI-DLC audit + factory events
  provenance: {requested_by: human|signal, principal: agent://factory/minion@tenant}
```

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| A. AI-DLC end-to-end as the factory | One method; repo-native; harness-neutral | Session-bound; human gates everywhere; no fleet scheduling, budgets or merge loop | Cannot reach lights-out or fleet scale |
| B. Ignore AI-DLC, build Uber-style platform only | Fastest path to loops | Re-invents planning, rules memory, audit taxonomy; weak Plan phase | Throws away the strongest Plan layer available |
| **C. AI-DLC plan contract + factory control plane** | Each does what it is good at; contract is portable | Two systems to integrate; Work Order is new surface to govern | **Chosen** |

## Consequences
- **Positive:** Plan quality and traceability from AI-DLC; loops and landing from the platform; harnesses stay swappable.
- **Negative:** We own the Work Order schema and the adapter that reads AI-DLC records; AI-DLC upgrades need contract tests.
- **Risks:** AI-DLC record format changes between releases → pin versions per tenant, run contract tests in CI of the adapter.

## Fitness function
- ≥90% of Feature-class Work Orders carry a valid `intent_ref` with approved units and contracts.
- Rework rate for AI-DLC-planned work ≥15% lower than unplanned agentic work (H2).

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
