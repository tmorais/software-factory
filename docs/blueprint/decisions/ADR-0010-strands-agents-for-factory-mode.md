# ADR-0010 — Strands Agents for every factory-mode agent

| Field | Value |
|---|---|
| Status | Experimental (12-week parity test) |
| Door | Two-way, with explicit kill criterion |
| Date | 2026-12-10 |
| Deciders | Dir. Factory Platform, Dir. ML Platform, Head of DX |
| Pillars affected | P03, P04, P06, P13 |
| Supersedes | P03-D03 (≥2 harnesses in factory mode), P03-D06 (AgentCore Harness for read-only agents) |
| Narrows | ADR-0002 — harness neutrality now applies to interactive mode |
| Revisit trigger | H11 kill criterion |

## Context
- Uber runs one central factory agent (Minion) and a custom review harness (Pydantic AI, read-only tools, 8-minute budget).
- Strands Agents is AWS's open-source agent SDK; AgentCore Harness exports to Strands code, and AgentCore Runtime hosts it.
- Harness CLIs (Claude Code, Codex, Kiro) ship mature coding loops: edit/patch tools, context compaction, subagents, caching.
  Uber attributes much of its ~50% cost-per-session reduction to harness tactics. A custom agent must earn that back.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** model providers are explicit configuration (`anthropic`, `ollama`, `bedrock`); unset or unknown fails closed. Strands' implicit `BedrockModel()` fallback is never reached (guarded by `agents/tests/test_models.py`). `bedrock-agentcore` moved to the `aws` extra; a plain HTTP entrypoint is needed for `local`.

All factory-mode agents (Auto-Fix, dependency upgrade, CVE, flaky test, migration, bugfix, AI Review, triage, risk
explainer, rule generator/adversary) are **built on Strands Agents**, packaged as versioned images, run on AgentCore Runtime,
and share an in-house **factory agent kit**: repo tools (read, grep, Zoekt search, patch, test runner), context compaction,
prompt caching, budget awareness, OTel instrumentation and the audit hook. Interactive harnesses remain multi-vendor and
AI-DLC-enabled (ADR-0002).

## Kill criterion (Experimental)
After 12 weeks, on FactoryBench write tasks, the Strands coding agent must reach ≥ 95% of the best headless harness's pass
rate at ≤ 110% of its cost per task. If not, write agents fall back to headless certified harnesses; read-only agents stay on Strands.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| **Strands everywhere** | One SDK, full control of loop, telemetry and policy; OSS; AWS-aligned | We rebuild coding-agent capabilities | **Chosen, gated by parity test** |
| Harness CLIs everywhere | Mature coding loops on day one | Vendor CLIs in headless mode; less control of tools and telemetry | Weaker control |
| Split by job | Best of both | Two agent stacks | Held as fallback |

## Consequences
- **Positive:** Uniform tools, budgets, Cedar checks and traces across every factory agent; no dependency on CLI release cadence.
- **Negative:** Factory agent kit becomes a product (≈6–8 engineers); parity work competes with loop features.
- **Risk:** Quality gap on hard write tasks → kill criterion and fallback path keep the door two-way.

## Fitness function
FactoryBench parity as above; agent land rate ≥ 60% for chartered classes.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
