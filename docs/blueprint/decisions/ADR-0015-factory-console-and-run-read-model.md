# ADR-0015 — Factory Console: one run read model, a thin UI shell per profile

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — the read API is additive and versioned under `/v1`; the UI shell can be swapped without touching the control plane |
| Date | 2026-12-11 |
| Deciders | Dir. SRE, Dir. Factory Platform, Security Engineering |
| Pillars affected | P01, P07, P09, P10, P11, P12 |
| Revisit trigger | Engineers need a second tool to answer "what happened to this Work Order" in > 20% of debugging sessions; or the Backstage run page (aws) cannot be served by the same read API |

## Context
- P10-D02 commits to a run page per Work Order (timeline, prompts/tool calls redacted, cost, verdicts, audit links), and
  P01 / `00-build-stack.md` put the Factory UI in Backstage plugins on EKS for the `aws` profile. P10 open question 3
  (build vs. buy for the run page) is still open.
- The `local` profile (ADR-0014) now runs real agents and real CI (local-profile steps 1–5). Today the only ways to see a
  run are `curl /v1/workorders/{id}`, the Temporal UI on :8233 (workflow history, not Work Orders, cost or verdicts) and
  `docker compose logs`. There is no list of Work Orders, no view of agent runs, and no fleet view.
- The data a full dashboard needs is spread across sources that are partly not built yet:

  | Data | Source | State |
  |---|---|---|
  | Work Order + current status | `workorder.Store` | In-memory, no `List` (step 7: Postgres) |
  | Live run state (branch, PR, SHA, spend, auto-fixes, risk, approver) | Temporal query `state` | Exists |
  | Run history across restarts | Temporal visibility (list/filter workflows) | Exists in Temporal, not exposed |
  | Timeline of decisions (checks, auto-fix, gate, land) | Audit events | Emitted; fakes only log them (step 8) |
  | Agent tool calls, tokens, model, latency | Strands OTel GenAI spans | Not collected (step 11) |
  | Queue wait | Lander | Fake (step 6) |
  | Cost per run / per tenant | Budget guard + audit | Per-run total only |

- Licenses checked 2026-12-11: Backstage Apache-2.0, Temporal UI MIT, Jaeger Apache-2.0, Prometheus Apache-2.0,
  OpenTelemetry Collector Apache-2.0, **Grafana AGPL-3.0** (fine to run unmodified as a separate service; modifying or
  embedding it would trigger AGPL obligations).

## Decision
We will build **one run read model** exposed as read-only endpoints on the Factory API (`/v1`), and render it with a
**thin UI shell per profile**: a small **Factory Console** served by factoryd in `local`, and the planned **Backstage
run-page plugin** in `aws`, both reading the same API. Deep links go to the tools that already own the detail
(Temporal UI for workflow history, Jaeger for traces, Grafana for SLO and cost panels) instead of re-implementing them.

### Read API (contract, both profiles)

| Endpoint | Returns | Backed by |
|---|---|---|
| `GET /v1/workorders?status=&class=&repo=&since=&limit=&cursor=` | Work Order summaries, newest first | Store `List` (step 7); Temporal visibility until then |
| `GET /v1/workorders/{id}` | Record + live `run` state (exists today) | Store + Temporal query |
| `GET /v1/workorders/{id}/timeline` | Ordered audit events + agent/CI attempts with SHA, cost, verdict | Audit store (step 8) |
| `GET /v1/runs/{id}/agent` | Agent invocations: model, tokens, cost, duration, tool-call names, redacted summary | OTel spans (step 11) |
| `GET /v1/stats?window=` | Counts by status/class, land rate, auto-fix rate, p50/p90 durations, spend | Store + audit |
| `GET /v1/events` (SSE) | Status changes for live refresh | Store change feed |

### Factory Console (local shell)
- Static HTML/JS embedded in factoryd (`embed.FS`), served at `/console`; no Node build step, no new container.
- Views: **Fleet** (stats tiles, Work Orders table with filters, live via SSE), **Work Order** (timeline, attempts,
  PR/branch/SHA links, cost vs. budget, risk and approver, kill-switch reasons), **Agent runs** (per-invocation model,
  tokens, tools, duration), and **System** (kill-switch flags from flagd, Temporal/flagd/agent/ci-runner health).
- Links out: Temporal UI (`:8233/namespaces/default/workflows/<id>`), Jaeger (trace by Work Order ID), GitHub PR.
- Fleet metrics for dashboards over time: factoryd exposes Prometheus `/metrics` (Work Orders by status, attempt
  durations, spend, queue wait); a provisioned Grafana dashboard is optional (`make up-observability`).

### Rules
1. **Read-only in v1.** Human-gate approval stays on `POST /v1/workorders/{id}/decision` with its own authorization
   (P08); the console may show the pending gate but not approve.
2. **Local only by default.** Published ports bind to `127.0.0.1` in Compose; run data never leaves the machine.
3. **Redaction at the API, not the UI.** The read model never returns prompts, tool arguments or file contents in v1;
   agent summaries pass through the same secret patterns as the pre-push check (P10 open question 1).
4. **No second backend.** The Backstage plugin (aws) and the console (local) consume the same `/v1` read endpoints.

## Options considered

| Option | License | Pros | Cons | Why not chosen |
|---|---|---|---|---|
| **Read API + thin Factory Console (local) + Backstage plugin (aws)** | in-house | One data contract for both profiles; no new container or toolchain locally; domain views (Work Orders, attempts, verdicts, cost) | We build and maintain a small UI | **Chosen** |
| Backstage run locally | Apache-2.0 | Same shell as `aws` | Node toolchain, Postgres, plugin build and ~1–2 GB RAM on a laptop; slow inner loop | Too heavy for the local profile; stays the `aws` shell |
| Grafana + Prometheus + Jaeger only | AGPL-3.0 / Apache-2.0 | Mature dashboards and traces, no UI code | Metrics and spans, not Work Orders: no timeline of verdicts, PR links or gate state; AGPL if embedded | Kept as linked, optional tools, not the primary view |
| Temporal UI only | MIT | Already running on :8233 | Shows workflow history, not Work Orders, cost, verdicts or agent runs | Linked from the console for history |
| Vendor LLM observability (Langfuse, etc.) | varies | Rich prompt/trace UI | New service and data store; prompts leave the control plane's redaction boundary; overlaps P10-D01 OTel | Revisit with P10 open question 3 |

## Consequences
- **Positive:** One place to answer "what is the factory doing and why", in both profiles. Builds the read API the
  Backstage plugin needs anyway. Puts the existing audit, OTel and budget data to work.
- **Negative / costs:** A small UI to own in factoryd. The read endpoints add load on the store and Temporal (bounded by
  pagination and caching).
- **Risks and mitigations:**
  - Leaking secrets or code through the UI → redaction rule 3; no prompts in v1; localhost binding.
  - Two shells drift → both consume only `/v1`; contract tests on the read endpoints.
  - Dashboard ahead of its data → ship in two cuts: v0 on today's data (store + Temporal query/visibility), v1 after
    steps 6, 7, 8 and 11.

## Fitness function
- 100% of Work Orders appear in the console list within 5 s of a status change (SSE).
- "What happened to Work Order X" (status, last verdict, PR, cost, reason) answerable from one console page, verified on
  every sandbox demo.
- Console page load p95 < 500 ms with 1,000 Work Orders locally.
- Zero prompts, tokens or secrets in read API responses (contract test with planted secrets).

## History
- 2026-12-11: Proposed. Adds local-profile step 14 (`platform/01-local-profile.md`) and pillar decision P10-D06.
- 2026-12-11: UI shell confirmed by the repo owner: Factory Console in factoryd for `local`, Backstage plugin for `aws`
  (Backstage-everywhere rejected). Status stays Proposed pending pillar-lead review.
