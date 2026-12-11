# 01 — Vision and Tenets

**Version:** 0.1 · **Owner:** VP Engineering · **Status:** Proposed

## Vision

In 18 months, defined classes of engineering work — dependency upgrades, CVE patches, flaky-test repair, codemod
migrations, reproducible bug fixes — flow from signal to production **without a human in the loop**, under policy, with
evidence. Every other class of work flows through the same factory with humans deciding *what* and *whether*, and
agents doing *how*.

The factory is a **product** with tenants, an API, an SLO, a cost model and a backlog. It is not a tool rollout.

## What "factory" means here

An end-to-end system where an idea moves through **Plan → Build → Verify → Review → Land → Operate → Observe**, agents
handle the hand-offs, and production signals feed the next plan. Uber's own warning frames the ambition: the gap between
the brochure factory and the real one is large, and their cycle time is still unsolved.

## Tenets (unless you know better ones)

1. **Teams own the why and the what; the factory owns the how.** Product teams supply intent, context, rules and budgets as
   config kept with code. The platform owns planning, building and verifying as managed infrastructure. A team that has to
   operate agents is a team the factory failed.

2. **Loops, not phases.** Every check runs in the fastest loop that can answer it. A lint failure found in CI is a defect in
   the inner loop. Phases (AI-DLC) organize *decisions*; loops organize *verification*.

3. **Autonomy is earned per work class, never granted per team.** A work class graduates from shadow to lights-out on
   evidence: replay pass rate, revert rate, blast radius. The same team can be lights-out for dependency bumps and
   human-gated for schema changes.

4. **Capacity before autonomy.** No autonomy step ships until CI, merge queue and deploy capacity are sized for the traffic it
   creates. Queues built for human pace jam at agent pace.

5. **Every success metric has a guardrail that must not worsen.** Throughput without a quality guardrail is a vanity metric.
   A green success metric with a red guardrail is "not a win yet."

6. **Contracts over tools.** We standardize AGENTS.md, skills, MCP, hooks, the Work Order schema and the audit schema. Harnesses
   and models are replaceable behind those contracts.

7. **Evidence is a by-product, not a ceremony.** Every agent action emits structured audit events at the moment it happens.
   If proving compliance requires a meeting, the design is wrong.

8. **The fixer never weakens the test.** No agent may delete tests, relax assertions, overwrite others' commits or reshape code
   to be testable in order to turn CI green. This is enforced by policy, not by prompt.

9. **Our code is the benchmark.** Models and harness defaults are chosen on an internal benchmark built from our own merged
   changes. Public leaderboards inform; they do not decide.

10. **The factory files its own bugs.** Friction observed by agents becomes a tracked defect automatically. Improvement is a
    loop, not a quarterly initiative.

## Non-goals (v0.1)

- Replacing human product judgment, architecture ownership or incident command.
- A single mandated IDE or harness for interactive work.
- Lights-out for changes touching auth, money movement, data deletion, schema migrations or public API contracts.
- Building our own foundation models.

## Changelog

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-10 | Initial tenets |
