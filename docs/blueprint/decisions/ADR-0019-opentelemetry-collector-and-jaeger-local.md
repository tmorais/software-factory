# ADR-0019 — OpenTelemetry SDKs, Collector and Jaeger as the local-profile telemetry stack, opt-in by environment

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead). OTLP is the contract (P10-D01); the Collector and Jaeger are replaceable backends. |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform |
| Pillars affected | P10, P08, P09 |
| Revisit trigger | Jaeger in-memory storage loses traces someone needs after a restart (add a durable store or Grafana Tempo); or the OTel Go or Python SDKs add more than one major version of churn per quarter |

## Context
- P10-D01 makes OpenTelemetry GenAI conventions the telemetry contract. Local-profile step 11 (ADR-0014) has to deliver it
  without AWS: the `aws` profile uses CloudWatch / AgentCore Observability for the same signals.
- ADR-0004 needs queue wait and land time as metrics; step 6 left `Lander.Observe` as the hook and a slog line.
- Strands already emits GenAI spans (model, token usage, tool calls). By default it also records prompts, model output and
  tool arguments and results as span events. Tool results here include repository file contents.
- Trust boundaries from ADR-0014 hold: the ci-runner runs repo-controlled commands on an `internal` network, and the agent
  gets an explicit environment allowlist.

## Decision
We will emit OpenTelemetry traces and metrics over OTLP from factoryd (Go SDK, gRPC) and from the agent (Strands'
built-in telemetry, OTLP/HTTP), collect them in an OpenTelemetry Collector (`otel/opentelemetry-collector-contrib:0.167.0`),
and view traces in Jaeger v2 (`jaegertracing/jaeger:2.23.0`, in-memory). Export is **opt-in**: no OTLP exporter is created or connected, and the agent's Strands telemetry stays off, unless
`OTEL_EXPORTER_OTLP_ENDPOINT` (or the traces / metrics variant) is set. Since #46 `telemetry.Setup` always installs an
in-process Prometheus reader for `/metrics` (pull only, no egress). `make up-otel`
starts the `otel` Compose profile and sets it for factoryd and the agent; `make up-app` and `make run` stay offline.
- Spans are created only in activities (`factory.agent.run`, `factory.agent.autofix`, `factory.ci.checks`,
  `factory.risk.score`, `factory.gate.evaluate`, `factory.land`), never in `workflow.go` (invariant 6). The Temporal
  `contrib/opentelemetry` tracing interceptor links workflow and activity spans into one trace per Work Order run.
- factoryd injects W3C `traceparent` into the agent HTTP call; the Python runtime extracts it, so agent spans join the trace.
- Metrics: `factory.workorders` (counter by status), `factory.lander.slot_wait` and `factory.lander.land_duration`
  (histograms by outcome and repo, ADR-0004).
- **Content stays out of traces.** The agent sets `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_unredacted_attributes=` (empty
  allowlist) before Strands starts, unless the operator already set that variable. Strands then replaces prompts, model
  output and tool arguments and results with a placeholder; model, token counts, latency and tool names remain.
- The ci-runner gets no telemetry configuration and no route to the Collector. The agent still receives only an explicit
  allowlist (two OTEL variables added). Collector and Jaeger ports bind to 127.0.0.1.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| OTel SDK + Collector + Jaeger, opt-in (chosen) | Same OTLP wire format as `aws`; one Collector config swaps backends; small footprint | Three more containers when on; in-memory traces | n/a |
| Always on | Simpler wiring | Network calls in tests and `make run`; breaks the "offline by default" property | Violates ADR-0014's no-surprise local run |
| Jaeger only (no Collector) | Fewer containers | No metrics path; backend change touches both services | Collector gives a metrics scrape and a seam |
| Grafana LGTM stack | Metrics, logs and traces in one UI | Heavy for step 11; the Console (ADR-0015) is the planned UI | Revisit with step 14 |
| Log-only metrics (status quo) | Zero dependencies | No traces; no GenAI view | Does not deliver P10-D01 |

## Consequences
- **Positive:** one trace per Work Order from API to agent tool calls; queue and land metrics for ADR-0004; no change to
  the default offline run; the `aws` profile reuses the instrumentation by pointing OTLP at its own Collector.
- **Negative / costs:** new Go dependencies (OTel API, SDK, OTLP gRPC exporters, Temporal contrib); one Python extra
  (`opentelemetry-exporter-otlp-proto-http`); Jaeger loses data on restart.
- **Risks and mitigations:** content leakage into traces, mitigated by default redaction and a test that the Strands
  switch redacts; workflow nondeterminism, mitigated by a test that `workflow.go` does not import OpenTelemetry; exporter
  outages, mitigated by an error handler that logs and never fails a Work Order. Work Order IDs appear as span attributes
  (`factory.work_order`); they are not secrets.

## Fitness function
- With no OTLP variable set, `telemetry.Setup` installs no exporter and makes no connection (`TestSetupIsOfflineNoopWithoutEndpoint`)
  and the agent's `setup()` returns false without touching Strands telemetry (`test_setup_is_a_noop_without_endpoint`).
- `workflow.go` imports no OpenTelemetry package (`TestWorkflowHasNoTelemetry`).
- The agent's default redaction switch makes Strands redact message content (`test_strands_tracer_redacts_with_the_default_switch`).
- `traceparent` is injected (`TestInvokePropagatesTraceparent`) and extracted (`test_traceparent_is_extracted_and_span_joins_the_caller_trace`).
- Live smoke after each Strands upgrade: a real agent run shows `chat`, `execute_tool` and `invoke_agent` spans and no file content.

## Kill criterion (if Experimental)
Not Experimental.

## History
- 2026-12-11: proposed with local-profile step 11.
- 2026-12-13: wording fixed for the always-on in-process Prometheus reader (#46); terminal Work Order duration is recorded once per transition (#50, `docs/specs/50-terminal-metrics-idempotent.md`).
