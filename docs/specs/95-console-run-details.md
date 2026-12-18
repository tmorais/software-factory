# Spec 95 — Console run details

| Field | Value |
|---|---|
| Issue | [#95](https://github.com/tmorais/software-factory/issues/95) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0024 |
| Status | Implemented |

## Problem
Operators need to distinguish time spent waiting to land from agent activity without losing the audit record when tracing fails.

## Scope
Extend the standalone Work Order view on initial load and refresh. No new backend, writes or trace collection.

## Contract
Read optional queue fields from GET /v1/workorders/{id} (spec 43). Fetch GET /v1/runs/{id}/agent
(spec 42) with the same Work Order ID and require a matching response. Show only selected metadata.
Accept trace links only for the matching 32-digit hexadecimal trace ID on localhost or 127.0.0.1 port 16686 over HTTP.

## Scenarios
- S95-1 Given a queued order, show state, position and wait when supplied, including slot wait for landing. Omit absent fields.
- S95-2 Given populated telemetry, show model, input and output tokens, tool counts and names and a safe trace link.
- S95-3 Given disabled, empty, unavailable or mismatched telemetry, explain the gap while retaining run and audit details.
- S95-4 Given partial or redacted data, distinguish zero from unknown, flag truncation and exclude unsafe links, prompts and arguments.

## Non-functional
Agent reads time out after five seconds. Render only validated model and tool names, counts and local trace links. Ignore raw errors and summaries.

## Verification
Run `make test-console` with fixture responses and inspect rendered nodes.

## Open questions
None.
