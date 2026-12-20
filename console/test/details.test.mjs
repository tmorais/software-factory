import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../dist/js/api.js";
import { workOrderView } from "../dist/js/views.js";
import { attrAllowed, findAll, textOf } from "../dist/js/vnode.js";
import { fakeFetch, record } from "./helpers.mjs";

const ok = (data) => ({ ok: true, data });
const timeline = ok({ source: "audit", events: [{ type: "audit_marker", at: "2026-12-01T00:00:00Z" }] });
const trace_id = "abc12345".repeat(4);
const trace_url = "http://localhost:16686/trace/" + trace_id;
const body = { work_order_id: "wo-1", status: "ok", invocations: [] };

async function detail(response, queue) {
  const fetch = fakeFetch({ "/v1/runs/wo-1/agent": response });
  const agent = await createApi(fetch).getAgent("wo-1").then(ok, (error) => ({ ok: false, error }));
  return workOrderView("wo-1", ok(record({ queue })), timeline, agent);
}

// spec: S95-1
test("queue displays only available timings and position", async () => {
  const res = { status: 200, body };
  assert.doesNotMatch(textOf(await detail(res)), /Landing queue/);
  const waiting = await detail(res, { state: "waiting", position: 2, wait_ms: 125 });
  assert.match(textOf(waiting), /State waiting Position 2 Wait 125 ms/);
  const landing = await detail(res, { state: "landing", slot_wait_ms: 0, held_ms: 42 });
  assert.match(textOf(landing), /State landing Wait 0 ms Slot held 42 ms/);
  assert.doesNotMatch(textOf(landing), /Position/);
});

// spec: S95-2
test("agent metadata and matching trace are joined by Work Order ID", async () => {
  const inv = { model: "local:27b", input_tokens: 123, output_tokens: 7, tool_calls: ["read_file"],
    tool_call_count: 1, trace_id, trace_url };
  const view = await detail({ status: 200, body: { ...body, invocations: [inv] } });
  assert.match(textOf(view), /Model local:27b Input tokens 123 Output tokens 7 Tool calls 1 Tools read_file/);
  assert.equal(findAll(view, (e) => e.attrs.href === trace_url).length, 1);
  assert.ok(attrAllowed("href", trace_url));
});

// spec: S95-3
test("telemetry gaps preserve audit and never echo server errors or other orders", async () => {
  for (const [response, expected] of [
    [new Error("secret"), /Telemetry unavailable/],
    [{ status: 503, body: { error: "secret" } }, /Telemetry unavailable/],
    [{ status: 200, body: { ...body, status: "degraded", reason: "jaeger not configured" } }, /Tracing disabled/],
    [{ status: 200, body }, /No agent invocations/],
    [{ status: 200, body: { work_order_id: "other", invocations: [{ model: "secret" }] } }, /Telemetry unavailable/],
  ]) {
    const text = textOf(await detail(response));
    assert.match(text, expected);
    assert.match(text, /audit_marker/);
    assert.doesNotMatch(text, /secret/);
  }
});

// spec: S95-4
test("partial metadata preserves zero and redaction without leaking arguments or arbitrary links", async () => {
  const unsafe = ["javascript:secret", trace_url + "?secret", trace_url.replace("localhost", "localhost.example")];
  for (const url of unsafe) assert.equal(attrAllowed("href", url), false);
  const invocations = [...unsafe, trace_url].map((url) => ({
    input_tokens: 0, output_tokens: null, model: "[redacted]", prompt: "secret", summary: "secret",
    tool_calls: ["[redacted]", "run(secret)", { arguments: "secret" }], trace_id: "other", trace_url: url,
  }));
  const view = await detail({ status: 200, body: { ...body, status: "degraded", truncated: true, invocations } });
  assert.match(textOf(view), /Partial telemetry.*Results truncated.*Input tokens 0 Output tokens unknown.*Tools \[redacted\]/);
  assert.doesNotMatch(JSON.stringify(view), /secret|Jaeger/);
});

// spec: S69-3
test("decision identity and revision survive rejection and merge", () => {
  for (const approve of [true, false]) {
    const decision = { approve, by: "owner", head_sha: "reviewed", proof_ref: "digest" };
    const view = workOrderView("wo-1", ok(record({ run: { ...record().run, decision, merge_sha: "squashed" } })), timeline, ok(body));
    const text = textOf(view);
    assert.ok(text.includes(approve ? "Decision Approved" : "Decision Rejected"));
    assert.match(text, /Decided by owner Decision SHA reviewed Proof SHA256 digest/);
    assert.match(text, /Merge SHA squashed/);
  }
});
