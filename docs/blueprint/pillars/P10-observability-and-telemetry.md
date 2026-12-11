# P10 — Observability & Factory Telemetry

| Field | Value |
|---|---|
| Accountable | Director, SRE / Production Engineering |
| Responsible | SRE, Factory Platform, Observability Platform |
| Consulted | FinOps, Security Engineering |
| Status | Proposed |
| Version | 0.4 |
| Last reviewed | 2026-12-11 |
| Next review | 2027-03-10 |
| Related | P09, P11, P12, P13 |

## 1. What this pillar decides
How every factory run, step, tool call, token and decision is traced; the run page engineers use to debug and tune;
factory SLOs; and how production signals flow back into Work Orders.

## 2. Signals from the sources
- **Uber:** AI Review comments link to a run page; power users need easy access to traces to tune the system; run traces are
  "in progress"; costly runs with fix suggestions "not yet"; Observe-phase metric: time to mitigate (guardrail: pages per
  on-call hour); on-call playbook ~10 minutes.
- **AI-DLC:** Audit trail and state file per intent; statusline; Operation phase includes observability setup and incident response.
- **AWS:** AgentCore Observability (traces and spans to CloudWatch, unified span destinations, fleet cost preview Dec 2026),
  Runtime metrics (`ActiveSessionCount`, `OverheadLatency`), AWS DevOps Agent for investigations (customers in preview reported
  up to 75% lower MTTR).

## 3. Drivers and constraints
- **Constraint:** One trace per Work Order across harness, gateway, CI, merge and deploy.
- **Driver:** Debuggability of agent behavior by tenants without platform help.
- **Driver:** Close the loop: production → new Work Order without human triage for chartered signals.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P10-D01 | OpenTelemetry GenAI conventions are the telemetry contract for all harnesses and services | Proposed | One-way | High | — |
| P10-D02 | Run page per Work Order: timeline, prompts/tool calls (redacted), cost, verdicts, links to audit | Proposed | Two-way | High | — |
| P10-D03 | Factory SLOs: availability of loops, verdict latency, queue waits; error budgets gate factory releases | Proposed | Two-way | Medium | — |
| P10-D04 | Signal-to-Work-Order routing for chartered signals (CVE feed, flaky detector, SLO burn with known runbook) | Proposed | Two-way | Medium | False Work Orders > 10% |
| P10-D05 | Costly-run detector with automated fix suggestions (context size, loops, retries) | Experimental | Two-way | Low | No cost reduction after 1 quarter |
| P10-D06 | One read-only run read model on the Factory API feeds every run page and dashboard, rendered by one Factory Console in both profiles: embedded pages in factoryd (v0), then a standalone web app (v1); no Backstage (ADR-0015) | Proposed | Two-way | Medium | A second tool is needed to explain a Work Order in more than 20% of debugging sessions |

### P10-D03 — Factory SLOs (initial)

| SLO | Target |
|---|---|
| AI Review verdict latency p90 | ≤ 10 min from PR open |
| Green-lane verdict latency p90 | ≤ 5 min from checks green |
| Auto-Fix first attempt p90 | ≤ 20 min from red CI |
| Factory API availability | 99.9% |
| Merge queue wait p90 (peak) | ≤ 30 min (shared with P07) |

## 5. Reference implementation on AWS
- Harness hooks and services emit OTel → ADOT collector → CloudWatch / AgentCore Observability; X-Ray for service traces.
- Run page: the Factory Console v1 web app on EKS (`factory-control`, behind SSO) reads the Factory API run read model
  (ADR-0015, P10-D06), which aggregates traces (CloudWatch / AgentCore Observability), Temporal workflow history, audit (Athena) and cost (fleet cost + CUR + LiteLLM spend logs).
- Metrics: Amazon Managed Service for Prometheus + Amazon Managed Grafana for factory SLOs and Argo Rollouts analysis.
- Signals: EventBridge rules from Inspector/ECR findings (CVE), CI flaky detector, CloudWatch SLO alarms → Work Order API.
- Local profile: the same console, as pages embedded in factoryd (`/console`, v0) and later the same web app in
  Compose (v1), linking to Temporal UI,
  Jaeger and an optional Grafana; Prometheus `/metrics` on factoryd (ADR-0015, `platform/01-local-profile.md` step 14).
- Incidents: AWS DevOps Agent for investigation; on-call playbook links the run page of the last changes on affected services.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Work Orders with end-to-end trace | ≥ 99% | — | Trace coverage job |
| Time to mitigate (production) | −13% | Pages per on-call hour flat | Incident tracker |
| Tenant self-serve debugging (tickets to platform per 1k runs) | ↓ 50% in 2 quarters | — | Support queue |
| Factory SLO attainment | ≥ 99% of windows | — | SLO dashboards |

## 7. Open questions
1. Prompt and completion retention: full, sampled, or redacted only?
2. Do tenants see other tenants' run pages (learning) or only their own (privacy)?
3. Build vs. buy for run page (vendor LLM observability vs. in-house)? ADR-0015 proposes in-house read model + thin
   shells and keeps vendor LLM observability as a revisit option.

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | OTel contract; traces for pilot harnesses; baseline dashboards | Dir. SRE | SRE, FP | Pilot runs traced |
| W1 | Run page v1; factory SLOs defined | Dir. SRE | FP | Run page linked from every AI comment |
| W2 | Signal → Work Order for CVE and flaky tests | Dir. SRE | SRE, FP | 2 signals automated |
| W3 | Costly-run detector; DevOps Agent integrated in incident flow | Dir. SRE | SRE | Time to mitigate −13% |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D05 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Backstage run page; Managed Prometheus/Grafana |
| 0.3 | 2026-12-11 | Run read model and local Factory Console (ADR-0015) | D06 |
| 0.4 | 2026-12-11 | One Factory Console for both profiles (v0 embedded, v1 web app); Backstage run page dropped (ADR-0015 revision) | D06 |
