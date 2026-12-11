# 02 — Synthesis: Uber's Factory × AWS AI-DLC × AWS Primitives

**Version:** 0.1 · **Owner:** Director Factory Platform · **Status:** Proposed

## Bottom line

Uber and AI-DLC solve **different halves** of the same problem, and neither is a factory on its own.

- **AI-DLC is a method engine that runs inside a developer's harness session.** It turns an intent into requirements,
  units, contracts and code through 5 phases and 33 stages, 14 agent personas, 11 workflow profiles, human approval
  gates, deterministic sensors, a learning loop that turns corrections into rules, and a 145-event audit trail. It is
  harness-neutral (Claude Code, Kiro, Codex, Cursor, opencode, Copilot) and lives in the repo.
- **Uber's factory is a managed platform around the change.** Model Gateway, MCP Gateway, agent runtimes, devpods,
  budgets, guardrails, five verification loops, risk-gated landing, self-healing CI, an internal benchmark (UberBench)
  and three self-improvement loops. Teams configure it; they do not operate it.

The blueprint joins them with a **Work Order contract**: AI-DLC produces an approved, traceable plan; the factory
executes, verifies, lands and observes it. AWS supplies most of the platform primitives through Bedrock AgentCore.

## What Uber proved (and what it cost)

| Signal | Reported value | Implication for us |
|---|---|---|
| AI adoption | 99% of engineers in October | Adoption is not the hard part; flow is |
| Factory agent share | ~15% of PRs from Minion, ~60% land rate | A central agent beats agent islands; 40% waste is the next frontier |
| Throughput | PRs/engineer +60%, lines changed ~2.5× | Volume grows faster than review and CI capacity |
| Work mix | New features 14%→36%; migrations 9%→2%; cleanup 20%→6% | Agents absorb toil first, freeing capacity for features |
| Cost | ~50% lower cost per session on same model (Jun→Aug) | Harness defaults and caching matter as much as model choice |
| Inner loop | ~20% fewer CI runs/PR; CI failure 35%→25% | Shift-left validation pays for itself |
| Self-healing CI | ~4K Auto-Fix PRs/month; −39% time-to-green | Fixers must be verified by a second agent |
| Green lane | ~100 projects; ~40% of their changes land via bot approval | Risk-gating is where autonomy actually lands |
| **Strain** | Merge queue wait 10 min → 3.5 h at peak; CI jobs 2×; **median PR land time 2×** | Throughput gains can be erased by queue physics |
| Open problem | Cycle time "not yet solved" | Treat cycle time as the north-star guardrail |

## Building-block mapping

| Factory capability (Uber) | AI-DLC contribution | AWS primitive | Gap we must build |
|---|---|---|---|
| Plan (specs, design approval) | Ideation + Inception stages, Mob Elaboration, units, contracts, NFRs, verification gates | Bedrock models via harness | Work Order schema linking plan → execution |
| Team context & instructions | Space memory: `org.md → team.md → project.md → phase → stage` (strict-additive), team knowledge, codekb | AgentCore Memory, Managed Knowledge Base | Org-wide context graph across repos |
| Skills marketplace | Skills per harness, plugins | AgentCore **Agent Registry** (agents, tools, skills, MCP; quarantine) | Skill quality scoring and regression tests |
| Model Gateway & budgets | Provider-agnostic; Bedrock config helper | AgentCore **Gateway** (routing, ordered fallback, circuit breaking, per-caller/tool/model rate limits) | Tier policy, approval workflow, chargeback |
| MCP Gateway | — | AgentCore Gateway + **Policy** (Cedar) + interceptors | Tool catalog governance |
| Agent runtimes / devpods | Swarm with worktrees, team mode | AgentCore **Runtime** (microVMs), **Runtime Instances** (EC2, nested virt.), **Harness** (managed agent), EKS | Hermetic devpod images per golden path |
| Inner loop (`validate --fix`) | **Sensors** (write-time and gate-time, advisory/blocking) | CodeBuild local agent, containers | Unified `factory validate` CLI across languages |
| PR loop (self-healing CI) | Build & Test, CI Pipeline stages | CodeBuild, Step Functions | Runbook-driven fixer + verifier agent |
| Review loop (AI Review) | Reviewer agents (architecture reviewer, stage reviewers) | AgentCore Harness with `allowedTools` (read-only) | Severity calibration, team review skills |
| Approval loop (green lane) | Human gates; Guard Policy | Cedar policies, Step Functions | Risk score + blast-radius model |
| Merge loop (self-repairing main) | — | CodeBuild batch, EKS | Merge queue at agent scale (Uber open-sourced `submitqueue`) |
| Operate / Observe | Operation phase: deploy, observability, incident response, feedback | CloudWatch, AgentCore Observability, **AWS DevOps Agent** | Prod signal → new Work Order |
| Security testing | DevSecOps agent, compliance agent | **AWS Security Agent** (design review, code review, pentest) | Policy for agent-originated changes |
| Durable workflows & tenancy | Intents, spaces, state file | Step Functions, EventBridge, DynamoDB | Factory control plane + API |
| Benchmark (UberBench) | — | AgentCore **Evaluations** (batch, online) | Mining pipeline from merged PRs |
| Self-improvement | Learning loop (corrections → rules) | Evaluations, Optimization (A/B) | Paper-cut capture, adversarial rule learning |
| Agent identity | — | AgentCore **Identity** (workload identities, OAuth, KMS-signed JWT) | Agent-as-principal in SCM and deploy |

> **v0.2:** the concrete build choices for each primitive (AWS managed vs. open source on EKS) are in [`platform/00-build-stack.md`](../platform/00-build-stack.md).

## Where the two models collide (design tensions)

| # | Tension | Uber position | AI-DLC position | Resolution in this blueprint |
|---|---|---|---|---|
| T1 | Phases vs. loops | "Think in loops, not phases" | 5 sequential phases with verification gates | Phases govern **decisions** (Plan); loops govern **verification** (Build→Land). See [ADR-0001](../decisions/ADR-0001-aidlc-as-plan-contract.md) |
| T2 | Human gates vs. lights-out | Bot approval stamp for low-risk changes | A gate needs a real human message; only an explicit machine-wide flag bypasses | Human gates stay for Plan; **policy gates** replace them only for chartered classes. See [ADR-0003](../decisions/ADR-0003-policy-gates-for-lights-out.md) |
| T3 | Session vs. platform | Managed factory mode, platform picks model | Runs in the developer's harness session | AI-DLC runs interactively *and* headless inside factory runtimes; state stays in repo |
| T4 | Ceremony vs. speed | Playbooks of 3–6 steps, 10 min–4 h | 30 stages for Feature/Enterprise; 5–7 for PoC/Bugfix/Express | Work class → AI-DLC profile mapping (P02); lights-out classes bypass the conductor |
| T5 | Rules learning | Generator + blind adversary, replay on past incidents, $5 cap, human merges | Human-confirmed corrections written to rule files | Use AI-DLC for capture, Uber-style adversarial replay for promotion (P13) |
| T6 | Throughput vs. flow | Volume up, land time doubled | Silent on delivery infrastructure | Capacity is a precondition. See [ADR-0004](../decisions/ADR-0004-delivery-capacity-before-autonomy.md) |

## What neither source answers (our real work)

1. **Risk scoring.** Uber gates on "low risk score and blast radius" but does not publish the model. We must build it (P07).
2. **Agent identity end-to-end.** Uber lists it as in progress. Commits, approvals and deploys must be attributable to an agent principal acting for a tenant (P08).
3. **Cross-repo context.** AI-DLC's codekb is per repository; BigTech changes cross service boundaries (P05).
4. **Cost-to-value.** Uber reports cost per session, not cost per landed change or per outcome (P12).
5. **Culture.** Uber reports engineers holding back good work rather than asking for budget. Budget design is a behavior design problem (P12, P14).
