# Spec 42: Agent runs from OTel spans and Jaeger deep links

| Field | Value |
|---|---|
| Issue | #42 (sub-issue of #36, Console v1) |
| Pillar / ADR | P10 / ADR-0015 (read API, rule 3 redaction), ADR-0019 (Collector, Jaeger, GenAI semconv), ADR-0020 (egress) |
| Status | Implemented |

## Problem
The v1 Console needs an "Agent runs" view: for one Work Order, each agent invocation with its model, tokens, cost, duration,
tool-call names and a redacted summary, plus a way to jump into Jaeger for the full trace (ADR-0015 read API table,
`GET /v1/runs/{id}/agent`). The data exists only as Strands GenAI spans in Jaeger (ADR-0019, local-profile step 11) and, for
cost, in the `agent.completed` audit event. Nothing reads either today.

## Scope
- **In:** `GET /v1/runs/{id}/agent` (read-only); a small Jaeger query client in `internal/api`; flags `-jaeger-query` /
  `JAEGER_QUERY_URL` (internal, factoryd to Jaeger) and `-jaeger-ui` / `JAEGER_UI_URL` (browser-facing links); Compose wiring
  of the query path on an internal network; a Jaeger link on the v0 Work Order page.
- **Out:** the v1 web app that renders this (#41), SSE (#40), the queue view (#43), per-invocation cost (Strands spans carry
  no cost), any write path, authentication (aws profile).

## Design choice: where the data comes from
**Primary: spans from the Jaeger query HTTP API. Enrichment: the audit `agent.completed` events.**
- Model, token counts, duration and tool-call names per invocation exist only in the spans. The audit event holds the branch
  and total `cost_usd` of the whole agent step, nothing per invocation, so audit alone cannot answer the view.
- Strands emits no cost, so cost comes from the audit event. It is reported as a Work Order total (`cost.agent_usd`), never
  divided across invocations (that would be a guess).
- Audit is always available in the `postgres` profile, so when Jaeger is off or down the response still returns `audit_runs`
  (one entry per `agent.completed`: time, branch, cost) next to `status: "degraded"` and a reason. The view degrades to
  less detail, not to an error.
- Rejected: reading OTLP from the Collector directly (no query API; would add a store). Rejected: a new trace store
  (a new technology, ADR-0019 already chose Jaeger). The Jaeger query API (`/api/v3/traces`) streams OTLP JSON envelopes. A structured 404 with “No traces found” is an empty search.
  It is plain JSON over HTTP, so the stdlib client is enough and no Go dependency is added.
- Trace lookup: `service=factory-agent` and tag `factory.work_order_id=<id>` (set by the agent via Strands
  `trace_attributes`). The Jaeger API returns the whole trace of each match, so child `chat` and `execute_tool` spans come with
  it; they are attached to their `invoke_agent` span by walking parent references.

## Contract
`GET /v1/runs/{id}/agent?limit=N` where `{id}` is the Work Order ID. `limit` is 1..50, default 20 (400 otherwise).

```json
{
  "work_order_id": "wo-1",
  "status": "ok | degraded",
  "reason": "jaeger not configured | jaeger unreachable | jaeger timeout | jaeger error | jaeger response invalid",
  "invocations": [{
    "trace_id": "hex", "span_id": "hex", "agent": "dependency-upgrader", "model": "claude-...",
    "started_at": "RFC 3339", "duration_ms": 1234,
    "input_tokens": 100, "output_tokens": 20,
    "tool_calls": ["read_file", "run_verify"], "tool_call_count": 2,
    "outcome": "ok | error",
    "summary": "dependency-upgrader: 2 tool calls (read_file, run_verify); 100 tokens in, 20 out; ok",
    "trace_url": "http://localhost:16686/trace/<trace_id>"
  }],
  "truncated": false,
  "cost": {"agent_usd": 0.42, "source": "audit", "reason": "when null"},
  "audit_runs": [{"at": "RFC 3339", "branch": "factory/x", "cost_usd": 0.42}],
  "jaeger_search_url": "http://localhost:16686/search?service=factory-agent&tags=..."
}
```
- 404 when the Work Order is unknown; 500 only when the store itself fails. Jaeger or audit trouble is never a 500.
- `invocations` is always an array. Token fields are null when the span has no usage attributes. `trace_url` and
  `jaeger_search_url` are omitted unless both the query URL and the UI URL are set (no dead links when the otel profile is off).
- Flags: `-jaeger-query` / `JAEGER_QUERY_URL` (default empty = off; Compose sets `http://jaeger:16686` under `make up-otel`),
  `-jaeger-ui` / `JAEGER_UI_URL` (browser-facing, default `http://localhost:16686`, like `TEMPORAL_UI_URL`).

## Scenarios

### S42-1: Invocations for a Work Order
- **Given** a Work Order with an agent trace in Jaeger (an `invoke_agent` span with model and token usage, `chat` and
  `execute_tool` children) and an `agent.completed` audit event with `cost_usd`
- **When** `GET /v1/runs/{id}/agent`
- **Then** 200, `status: "ok"`, one invocation with model, input and output tokens, `duration_ms`, tool-call names in
  call order, a summary and `cost.agent_usd` from the audit event; the Jaeger query asked for service `factory-agent` and the Work Order tag
- **Test level:** unit (httptest fake Jaeger)

### S42-2: Prompts, tool arguments and file contents are never returned
- **Given** spans that carry prompt text, completion text, tool arguments, tool results with file contents and a secret-looking
  value in tags and log fields, and a tool name that looks like content
- **When** the endpoint is called
- **Then** none of those strings appear anywhere in the response body; unsafe tool names become `[redacted]`
- **Test level:** unit

### S42-3: Jaeger off or unreachable
- **Given** (a) no Jaeger query URL, (b) Jaeger returning HTTP 500, (c) Jaeger closed, (d) invalid JSON, with audit data
- **When** the endpoint is called
- **Then** 200 with `status: "degraded"`, a `reason` per case, empty `invocations`, `audit_runs` and `cost` still filled from audit,
  and no link fields when Jaeger is not configured
- **Test level:** unit

### S42-4: Unknown Work Order
- **Given** an ID not in the store
- **When** the endpoint is called
- **Then** 404 and Jaeger is not queried
- **Test level:** unit

### S42-5: Bounded trace lookup
- **Given** a `limit` query value, a Jaeger that is slow, and a Jaeger that returns more traces than asked
- **When** the endpoint is called
- **Then** the Jaeger request carries `query.search_depth=<n>` (default 20, max 50, 400 outside 1..50) and a lookback; a call slower than the
  timeout returns `degraded` with `jaeger timeout` within the bound; the response body read is capped; more invocations than
  `limit` are cut and `truncated` is true; tool-call names per invocation are capped
- **Test level:** unit

### S42-6: Deep links from `-jaeger-ui`
- **Given** `JAEGER_UI_URL` set to a browser-facing base URL that differs from the internal query URL
- **When** the endpoint is called, and when the v0 Work Order page is rendered
- **Then** `trace_url` is `<ui>/trace/<trace_id>` and `jaeger_search_url` filters by the Work Order tag, both built from the UI base
  and never the internal URL; a trace ID that is not hex produces no link; the v0 page shows a Jaeger link
- **Test level:** unit

### S42-7: No new egress
- **Given** the Compose file
- **When** the networks of `factoryd` and `jaeger` are inspected
- **Then** they share a new `internal: true` network (`obs`) and `jaeger` is in factoryd's `NO_PROXY`, so the query never uses
  the egress proxy; the agent and ci-runner are not on `obs`; no new published port and no non-internal network added to factoryd
- **Test level:** unit (parses `docker-compose.yml`)

## Non-functional
- Redaction (ADR-0015 rule 3): the response is built from an allow-list of span fields (operation name, model, token counts,
  tool name, start, duration, error flag). Tags and logs are never copied. The summary is generated from those fields, not taken from span
  content. Tool names must match `^[A-Za-z0-9_.:-]{1,64}$` and not the sensitive-key pattern, otherwise `[redacted]`.
  ADR-0019 already keeps content out of the spans; this is the second line of defense.
- Bounds: Jaeger timeout 3 s, response body read capped at 8 MiB, lookback 7 days, at most 50 invocations, 200 tool names
  per invocation. One Jaeger call per request, no retries.
- Read-only: GET only; the client never sends bodies.
- Telemetry off (`make up`, `make run`): no connection is attempted, response is `degraded: "jaeger not configured"`.

## Open questions
None. No new technology: Jaeger (ADR-0019) and the Go stdlib HTTP client.
