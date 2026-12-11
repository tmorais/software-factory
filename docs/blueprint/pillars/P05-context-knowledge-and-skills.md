# P05 — Context, Knowledge & Skills

| Field | Value |
|---|---|
| Accountable | Head of Developer Experience |
| Responsible | Developer Experience, Factory Platform, Search/Code Intelligence |
| Consulted | Architecture Council, Security Engineering |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0002, P01, P13 |

## 1. What this pillar decides
What an agent knows at the start of a task: instructions, rules, repo knowledge, cross-repo context, organizational
knowledge and skills; who curates each; and how quality is measured.

## 2. Signals from the sources
- **Uber:** Context Graph, Knowledge Bases and a Skills Marketplace as platform blocks; >1M skill runs per month; team context
  includes memory, meetings/chats, instructions file and team skills. Regression detection for skills and rules: "not yet."
- **AI-DLC:** Five-layer strict-additive rule chain `org → team → project → phase → stage`; guardrail sections (`Forbidden`,
  `Mandated`, `Corrections`); per-agent knowledge (framework) plus team knowledge per space; codekb per repository from Reverse
  Engineering (9 brownfield artefacts); practices discovery writes affirmed team practices to standing config.
- **AWS:** AgentCore Memory (short/long-term, namespaces, direct ingestion), Managed Knowledge Base (managed RAG via gateway),
  Agent Registry (agents, tools, skills, MCP servers; sharing; quarantine).

## 3. Drivers and constraints
- **Constraint:** Rules and instructions are reviewable text in the repo; no hidden prompt state.
- **Driver:** Context precision (right files, right rules) over context volume; cost scales with tokens.
- **Driver:** Cross-repo understanding for service-boundary changes.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P05-D01 | AI-DLC rule chain is the single rules system; AGENTS.md points to it | Proposed | One-way | High | — |
| P05-D02 | Org Context Graph: service catalog + ownership + dependency graph + codekb summaries, exposed via MCP | Proposed | One-way | Medium | Context precision metric does not improve within 2 quarters |
| P05-D03 | Skills live in repo folders (`SKILL.md`), are registered in AgentCore Agent Registry, and pass a regression suite before promotion | Proposed | Two-way | Medium | — |
| P05-D04 | Three skill scopes: global (platform), domain (language/framework), team; team skills cannot override global security skills | Proposed | Two-way | High | — |
| P05-D05 | Meetings/chats ingestion is opt-in per team and excluded from factory-mode contexts by default | Proposed | Two-way | Medium | Privacy review outcome |

### P05-D02 — Org Context Graph
- **Nodes:** service, repo, team, API contract, data store, runbook, incident, ADR.
- **Edges:** owns, depends-on, calls, emits/consumes, documented-by, caused-by.
- **Feeds:** service catalog, CODEOWNERS, build graph, AI-DLC codekb artefacts per repo, incident tracker, ADR repos.
- **Access:** MCP tools `context.lookup_service`, `context.impact(paths)`, `context.owners(paths)`, `context.related_incidents(paths)`.
- **Why:** AI-DLC codekb is per repository; the graph links repos so agents compute blast radius and owners (P07 risk score).

### P05-D03 — Skill lifecycle
`draft PR → schema + lint → regression suite (golden tasks, look-alikes) → registry: quarantined → promoted → deprecated`.
Uber's playbook "Create or update a skill" (~4 h) is the human workflow; the registry enforces states.

## 5. Reference implementation on AWS
- **Graph store:** Amazon Neptune (or a relational graph in Aurora) refreshed by EventBridge on merges and catalog changes.
- **Code search:** Zoekt on EKS behind an MCP server (fast trigram search across monorepos and the service-repo tail).
- **Retrieval:** Managed Knowledge Base for runbooks, ADRs and docs; AgentCore Memory namespaces per tenant for durable facts.
- **Registry:** AgentCore Agent Registry for skills, tools and MCP servers, with quarantine for unreviewed entries.
- **Exposure:** All context reached through AgentCore Gateway (MCP), governed by Policy.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Context precision (files read that were changed or cited / files read) | ≥ 0.35 | Task success flat | Run traces |
| Tokens per landed change | −25% in 2 quarters | Land rate not lower | Gateway + SCM |
| Skills with regression suite | 100% of promoted skills | — | Registry |
| Skill regressions caught pre-promotion | ≥ 80% of later-reverted skill changes | — | Registry + incidents |

## 7. Open questions
1. Who owns the Context Graph data quality: DX or the service catalog team? (Q8)
2. How long do memories persist, and how are they corrected or forgotten?
3. Should incident data be visible to all agents or scoped to owning teams?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | AGENTS.md + AI-DLC memory templates; codekb on pilot repos | Head DX | DX | 10 pilot repos configured |
| W1 | Agent Registry with quarantine; 20 global skills with suites | Head DX | DX | Registry is the only install path |
| W2 | Context Graph v1 via MCP (owners, impact, related incidents) | Head DX | DX, Code Intel | Used by risk score (P07) |
| W3 | Skill and rule regression detection on every change | Head DX | DX, FP | Regression gate live |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Zoekt code search |
