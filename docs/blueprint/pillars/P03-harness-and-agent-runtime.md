# P03 — Harness & Agent Runtime

| Field | Value |
|---|---|
| Accountable | Director, Factory Platform |
| Responsible | Factory Platform (runtime), Developer Experience (harness certification) |
| Consulted | Security Engineering, SRE, FinOps |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0002, P04, P08, P10 |

## 1. What this pillar decides
Where agents execute (interactive and factory mode), how harnesses are certified and packaged, how devpods are built,
and how long-running durable workflows are orchestrated.

## 2. Signals from the sources
- **Uber:** Building blocks include agent runtimes, devpods, emulator & simulator, Grid, web browsers. Platform has durable
  long-running workflows. Review harness is custom (Pydantic AI), read-only tools only, 8-minute fixed budget. Two CI-heal
  modes: babysitting skills or a managed platform setting.
- **AI-DLC:** One core, many harnesses; hybrid execution (inline stages for interaction, subagent stages for autonomous work);
  swarm builds Units in parallel worktrees; human gates render natively per harness.
- **AWS:** AgentCore **Runtime** (managed microVMs; V2 snapshot starts default for new runtimes Dec 2026), **Runtime Instances**
  (EC2 in your account, long sessions, GPUs, nested virtualization), **Harness** (managed agent: `CreateHarness`/`InvokeHarness`,
  built-in planning/filesystem/subagents, `allowedTools`, lifecycle hooks, exportable to Strands; GA Jun 2026), file mounts
  (S3, EFS), Code Interpreter, Browser. Step Functions for durable orchestration. Kiro autonomous agent as a frontier agent.

## 3. Drivers and constraints
- **Constraint:** Agents never run with standing credentials on engineer laptops in factory mode.
- **Constraint:** Hermetic, reproducible environments per golden path (same image in inner loop, factory and CI).
- **Driver:** Cold start < 30 s for interactive factory sessions; cost per agent-hour.
- **Driver:** Harness swappability (ADR-0002).

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P03-D01 | Two modes: interactive (engineer's machine/cloud IDE) and factory (managed runtime) | Proposed | One-way | High | — |
| P03-D02 | Factory runtime tiers by job shape (table below) | Proposed | Two-way | Medium | Cost/agent-hour or cold-start SLO breached 2 months |
| P03-D03 | Harness certification suite against the six contracts; factory mode runs ≥2 certified harnesses | Superseded | Two-way | Medium | Superseded by ADR-0010; certification kept for interactive mode |
| P03-D04 | Devpod images per golden path, built once, used in inner loop, factory and CI | Proposed | One-way | High | — |
| P03-D05 | Orchestration on Step Functions (standard) with EventBridge; no custom workflow engine | Superseded | Two-way | Medium | Superseded by ADR-0007 (Temporal) |
| P03-D06 | Read-only agents (review, triage) use AgentCore Harness with `allowedTools`; write agents use packaged harnesses | Superseded | Two-way | Medium | Superseded by ADR-0010 (Strands everywhere) |
| P03-D07 | Hybrid substrate: AgentCore for the agent plane, EKS for open-source control and build services (ADR-0006); `aws` profile only, local runs Docker (ADR-0014) | Proposed | One-way | High | EKS toil > 15% of Factory Platform capacity |
| P03-D08 | Temporal on EKS orchestrates every loop, playbook and campaign (ADR-0007) | Proposed | One-way | Medium | Temporal ops > 3 FTE or availability < 99.9% |
| P03-D09 | All factory-mode agents built on Strands Agents with a shared factory agent kit (ADR-0010) | Experimental | Two-way | Medium | H11 kill criterion |

### P03-D02 — Runtime tiers

| Job shape | Examples | Runtime | Why |
|---|---|---|---|
| Short, read-only, bursty | AI Review, paper-cut triage, risk scoring explanation | Strands agent on AgentCore Runtime | No infra; fixed budget; tool allow-list |
| Medium, write, repo checkout | Bugfix, dependency upgrade, Auto-Fix | AgentCore Runtime with S3/EFS mounts, devpod image | Managed isolation; session scale |
| Long, heavy builds, emulators | Mobile builds, monorepo full builds, migrations | AgentCore Runtime Instances (EC2, nested virt.) or EKS devpods | Long sessions, big disks, simulators |
| Interactive cloud IDE | Engineer + agent pairing | Devpods on EKS (or Runtime Instances) | Persistent workspace |

### P03-D03 — Harness certification
Certification checks: reads `AGENTS.md` and AI-DLC memory; loads skills from registry; reaches tools only via MCP Gateway;
emits hook events in the factory audit schema; exports OTel GenAI spans; runs headless with a Work Order input; honors
`allowedTools`; respects budget signals from the gateway. Initial target set: Claude Code, Kiro CLI, Codex CLI (all
supported by AI-DLC); Cursor, opencode and Copilot certified for interactive mode only until headless parity is proven.

## 5. Reference implementation on AWS

```
EventBridge (work_order.created)
   └─> Temporal workflow on EKS (loop / playbook / campaign)          [ADR-0007]
         ├─> AgentCore Runtime session  (devpod image: golden-path-go:2026.12)
         │      Strands agent + factory agent kit ── MCP ──> AgentCore Gateway ──> tools, Bedrock, LiteLLM (P04)   [ADR-0010, ADR-0009]
         │      mounts: S3 (artefacts), EFS (cache)          identity: AgentCore Identity (P08)
         ├─> Buildkite agents on EKS + Bazel remote exec (P06)   [ADR-0011]
         └─> emits OTel spans ──> AgentCore Observability / CloudWatch (P10)
```

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Factory session cold start p90 | < 30 s | — | Runtime metrics |
| Cost per agent-hour (medium tier) | −20% YoY | Land rate not lower | Cost and usage + Observability |
| Harness-specific defect share | < 25% | — | Defect tracker |
| Environment parity defects (works in factory, fails in CI) | < 2% of failures | — | CI analytics |

## 7. Open questions
1. Which data classes may run in AWS-managed microVMs vs. only in Runtime Instances in our accounts? (Q7)
2. Do we standardize devpods on EKS for interactive use or adopt a managed cloud IDE?
3. How many concurrent factory sessions at peak by month 12? (sizing input for P07 capacity model)

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Golden-path devpod images (top 3 stacks); one certified harness headless on AgentCore Runtime | Dir. FP | FP | 100 factory runs/day |
| W1 | Certification suite; second harness certified; Step Functions playbook skeleton | Dir. FP | FP, DX | 2 harnesses in factory mode |
| W2 | Runtime Instances / EKS tier for heavy jobs; AgentCore Harness for review | Dir. FP | FP | Mobile and monorepo builds in factory |
| W3 | Autoscaling by queue depth; per-tenant concurrency quotas | Dir. FP | FP, SRE | Peak load without queueing > 5 min |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D06 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | D03, D05, D06 superseded; D07–D09 added |
