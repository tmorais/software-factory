# ADR-0015 — Factory Console: one run read model, one console for both profiles (no Backstage)

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — the read API is additive and versioned under `/v1`; the console can be replaced without touching the control plane |
| Date | 2026-12-11 |
| Deciders | Dir. SRE, Dir. Factory Platform, Security Engineering |
| Pillars affected | P01, P07, P09, P10, P11, P12 |
| Revisit trigger | Engineers need a second tool to answer "what happened to this Work Order" in > 20% of debugging sessions; or the console needs portal features (catalog, plugins from other teams) that a standalone web app cannot reasonably provide |

## Context
- P10-D02 commits to a run page per Work Order (timeline, prompts/tool calls redacted, cost, verdicts, audit links).
  P01, P10 §5 and `00-build-stack.md` put the Factory UI in Backstage plugins on EKS for the `aws` profile; this ADR
  moves away from that. P10 open question 3 (build vs. buy for the run page) is still open.
- Backstage brings a Node/React plugin toolchain, its own Postgres and an EKS deployment to operate (counted in the
  roadmap's EKS platform-ops staffing), mainly to host a handful of factory pages. The factory has no catalog or
  cross-team plugin need yet that would justify it.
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
We will build **one run read model** exposed as read-only endpoints on the Factory API (`/v1`), and **one Factory
Console** that reads only that API, in both profiles. We will **not** build a Backstage plugin. The console evolves in
two cuts: **v0** is a few static pages embedded in factoryd; **v1** is a standalone **Factory Console web page** (its own
deployable web app) that replaces both the embedded pages and the planned Backstage run page. Deep links go to the
tools that already own the detail (Temporal UI for workflow history, Jaeger for traces, Grafana for SLO and cost
panels) instead of re-implementing them.

### Read API (contract, both profiles)

| Endpoint | Returns | Backed by |
|---|---|---|
| `GET /v1/workorders?status=&class=&repo=&since=&limit=&cursor=` | Work Order summaries, newest first | Store `List` (step 7); Temporal visibility until then |
| `GET /v1/workorders/{id}` | Record + live `run` state (exists today) | Store + Temporal query |
| `GET /v1/workorders/{id}/timeline` | Ordered audit events + agent/CI attempts with SHA, cost, verdict | Audit store (step 8) |
| `GET /v1/runs/{id}/agent` | Agent invocations: model, tokens, cost, duration, tool-call names, redacted summary | OTel spans (step 11) |
| `GET /v1/stats?window=` | Counts by status/class, land rate, auto-fix rate, p50/p90 durations, spend | Store + audit |
| `GET /v1/events` (SSE) | Status changes for live refresh | Store change feed |

### Factory Console v0: embedded pages (local, now)
- Static HTML/JS embedded in factoryd (`embed.FS`), served at `/console`; no build step, no new container.
- Built on today's data: Work Order list (Temporal visibility), Work Order page (store + Temporal query), System view.
- Views: **Fleet** (stats tiles, Work Orders table with filters, live via SSE), **Work Order** (timeline, attempts,
  PR/branch/SHA links, cost vs. budget, risk and approver, kill-switch reasons), **Agent runs** (per-invocation model,
  tokens, tools, duration), and **System** (kill-switch flags from flagd, Temporal/flagd/agent/ci-runner health).
- Links out: Temporal UI (`:8233/namespaces/default/workflows/<id>`), Jaeger (trace by Work Order ID), GitHub PR.
- Fleet metrics for dashboards over time: factoryd exposes Prometheus `/metrics` (Work Orders by status, attempt
  durations, spend, queue wait); a provisioned Grafana dashboard is optional (`make up-observability`).

### Factory Console v1: standalone web page (evolution, both profiles)
- A separate web app with its own image and release cadence, talking only to the `/v1` read API (CORS-free behind the
  same origin, or via a reverse proxy). It replaces the v0 embedded pages and is the `aws` run page.
- Adds what v0 cannot carry well: the decision timeline (step 8), agent runs with model/tokens/tools (step 11), queue
  view (step 6), fleet stats and live SSE updates, saved filters, deep-linkable URLs shared in PRs and AI Review
  comments (P06, P10 W1 exit criterion).
- `local`: one more Compose service bound to `127.0.0.1`. `aws`: a container on EKS in `factory-control` behind the
  org's SSO (OIDC), with per-tenant visibility (P10 open question 2).
- Stack: open, decided when v1 starts. Criteria: static build served by a small container, no server-side state,
  OSS license compatible with ADR-0014, accessible, works without a JS framework lock-in to the API (the API stays the
  contract). v0 pages are throwaway, not a foundation to keep.

### Rules
1. **Read-only in v0 and v1.** Human-gate approval stays on `POST /v1/workorders/{id}/decision` with its own
   authorization (P08); the console may show the pending gate but not approve. Approving from the console needs its
   own decision.
2. **Local only by default.** Published ports bind to `127.0.0.1` in Compose; run data never leaves the machine. In
   `aws` the v1 console sits behind SSO; there is no anonymous access.
3. **Redaction at the API, not the UI.** The read model never returns prompts, tool arguments or file contents in v1;
   agent summaries pass through the same secret patterns as the pre-push check (P10 open question 1).
4. **No second backend.** Every console version, in every profile, consumes only the `/v1` read endpoints.

## Options considered

| Option | License | Pros | Cons | Why not chosen |
|---|---|---|---|---|
| **Read API + one Factory Console: embedded pages (v0) → standalone web page (v1), both profiles** | in-house | One data contract and one UI everywhere; no portal to operate; v0 costs almost nothing; v1 is a normal web app any engineer can work on | We own a web app (v1); no plugin ecosystem | **Chosen** |
| Read API + console (local) + Backstage plugin (aws) | Apache-2.0 | Fits the original blueprint (P01, P10); portal and catalog for later | Two UIs to keep in step; Backstage on EKS to run (Node toolchain, Postgres, upgrades) for a few pages | Previously chosen (see History); dropped: cost of a portal without a portal need |
| Backstage in both profiles | Apache-2.0 | One shell | Node toolchain, Postgres, plugin build and ~1–2 GB RAM on a laptop; slow inner loop | Too heavy for the local profile |
| Grafana + Prometheus + Jaeger only | AGPL-3.0 / Apache-2.0 | Mature dashboards and traces, no UI code | Metrics and spans, not Work Orders: no timeline of verdicts, PR links or gate state; AGPL if embedded | Kept as linked, optional tools, not the primary view |
| Temporal UI only | MIT | Already running on :8233 | Shows workflow history, not Work Orders, cost, verdicts or agent runs | Linked from the console for history |
| Vendor LLM observability (Langfuse, etc.) | varies | Rich prompt/trace UI | New service and data store; prompts leave the control plane's redaction boundary; overlaps P10-D01 OTel | Revisit with P10 open question 3 |

## Consequences
- **Positive:** One place and one UI to answer "what is the factory doing and why", in both profiles. No Backstage
  to operate. Puts the existing audit, OTel and budget data to work.
- **Negative / costs:** We own a web app from v1 (build, auth integration, accessibility). No Backstage catalog or
  plugin ecosystem; if a portal is needed later, the read API can feed a plugin then. The read endpoints add load on the
  store and Temporal (bounded by pagination and caching).
- **Blueprint text to update:** P01 (Factory UI), P10 §5 and P10-D06, `00-build-stack.md` (portal row, component
  map, `factory-control` account, open question 5), ADR-0014 port row, roadmap W1 "Backstage factory plugins", README.
- **Risks and mitigations:**
  - Leaking secrets or code through the UI → redaction rule 3; no prompts in v1; localhost binding.
  - v0 pages harden into the product → v0 is explicitly throwaway; v1 is a separate deployable.
  - Dashboard ahead of its data → v0 on today's data (store + Temporal query/visibility), v1 after steps 6, 7, 8
    and 11.
  - Exposure in `aws` → SSO in front of v1 before it is reachable; per-tenant filtering in the read API, not the UI.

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
- 2026-12-11: Revised by the repo owner: no Backstage plugin. Superseded decision text: "render it with a thin UI shell
  per profile: a small Factory Console served by factoryd in `local`, and the planned Backstage run-page plugin in
  `aws`, both reading the same API." Now one console for both profiles, evolving from embedded pages (v0) to a
  standalone web page (v1). Status stays Proposed.
- 2026-12-13: v1 progress: `GET /v1/stats` and Prometheus `/metrics` (OTel Prometheus exporter, pull only) implemented in factoryd; status unchanged.
- 2026-12-13: v1 progress: `GET /v1/runs/{id}/agent` implemented (spec `docs/specs/42-agent-runs.md`): invocations from Jaeger GenAI spans (query API, allow-listed fields only), cost from `agent.completed` audit events, degraded response with a reason when Jaeger is off; Jaeger deep links from `-jaeger-ui`; status unchanged.
- 2026-12-13: v1 progress: queue position and wait read path (`GET /v1/queue`, `queue` on the Work Order read model, spec `docs/specs/43-queue-view.md`); in-memory per process, history stays in the OTel metrics; status unchanged.
- 2026-12-13: v1 progress: `GET /v1/events` SSE live refresh implemented (polls `Store.List(Since)` per stream, no LISTEN/NOTIFY; spec `docs/specs/40-sse-events.md`); status unchanged.
