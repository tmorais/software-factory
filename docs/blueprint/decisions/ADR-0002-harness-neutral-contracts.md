# ADR-0002 — Standardize contracts, not harnesses

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way for which harnesses are supported; one-way for the contract set |
| Date | 2026-12-10 |
| Deciders | Dir. Factory Platform, Head of Developer Experience, Security Engineering |
| Pillars affected | P03, P05, P08 |
| Revisit trigger | H9 kill criterion; or one harness exceeds 80% of factory-mode runs for 2 quarters |

## Context
- AI-DLC ships one harness-neutral core with thin adapters for Claude Code, Kiro (IDE/CLI), Codex CLI, Cursor, opencode
  and GitHub Copilot. Methodology is identical; mechanics differ per harness.
- Uber standardized on one factory agent (Minion) for managed mode while letting engineers choose models interactively.
- The harness market changes quarterly. Locking to one harness is a bet on a vendor's roadmap.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** in `local`, Tools are in-process Strands tools or MCP servers in Compose (no AgentCore Gateway), Telemetry goes to an OpenTelemetry Collector instead of CloudWatch, and Skills load from repo folders without Agent Registry. The contracts themselves are unchanged.

> **Scope narrowed by ADR-0010 (2026-12-10):** harness neutrality applies to interactive mode. Factory-mode agents are built on Strands Agents and must honor the same six contracts.

We will standardize six **contracts** and certify harnesses against them. Interactive mode: any certified harness.
Factory mode: a certified harness packaged as a hermetic runtime image, selected per work class by benchmark (ADR-0005).

| Contract | Standard | Owner |
|---|---|---|
| Instructions | `AGENTS.md` at repo root + AI-DLC space memory (`org/team/project.md`) | DX |
| Skills | `SKILL.md` folders, registered in AgentCore Agent Registry | DX |
| Tools | MCP via AgentCore Gateway only (no direct tool credentials in harness) | Factory Platform |
| Hooks | Pre/post tool-use hooks emitting the factory audit schema | Factory Platform |
| Telemetry | OpenTelemetry GenAI semantic conventions → CloudWatch / AgentCore Observability | SRE |
| Work Order | Schema in ADR-0001 | Factory Platform |

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| A. Single mandated harness | Lowest support cost; deepest integration | Vendor lock; engineer resistance; slow to adopt better harnesses | Bet concentration |
| B. Free choice, no contracts | Zero friction | Ungovernable; no fleet metrics; no policy | Unsafe at scale |
| **C. Contracts + certification** | Swappable; governable; AI-DLC already provides the neutral core | Lowest-common-denominator risk; certification overhead | **Chosen** |

## Consequences
- **Positive:** Model and harness competition stays alive; policy and telemetry are uniform.
- **Negative:** Harness-specific features (e.g., native subagents) need adapter work; parity testing per release.
- **Risks:** Contract drift → quarterly certification suite run against each harness release.

## Fitness function
- Harness-specific defects < 25% of factory defects (H9).
- New harness certified in ≤ 6 weeks.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
