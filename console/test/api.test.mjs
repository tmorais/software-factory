import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi, ApiError } from "../dist/js/api.js";
import { fakeFetch, summary, record } from "./helpers.mjs";

// spec: S41-1
test("list requests /v1/workorders and maps the page", async () => {
  const f = fakeFetch({
    "/v1/workorders": { status: 200, body: { items: [summary(), summary({ id: "wo-2" })], temporal_visibility: "ok" } },
  });
  const page = await createApi(f).listWorkOrders({});
  assert.equal(f.calls[0].url, "/v1/workorders");
  assert.deepEqual(page.items.map((i) => i.id), ["wo-1", "wo-2"]);
  assert.equal(page.next_cursor, undefined);
});

// spec: S41-2
test("list passes filters and returns next_cursor", async () => {
  const url = "/v1/workorders?status=running&class=bugfix&repo=acme%2Fapi&limit=20&cursor=c1";
  const f = fakeFetch({ [url]: { status: 200, body: { items: [], next_cursor: "c2", temporal_visibility: "ok" } } });
  const page = await createApi(f).listWorkOrders({
    status: "running", class: "bugfix", repo: "acme/api", limit: "20", cursor: "c1",
  });
  assert.equal(f.calls[0].url, url);
  assert.equal(page.next_cursor, "c2");
});

// spec: S41-3
test("get and timeline use encoded ids", async () => {
  const f = fakeFetch({
    "/v1/workorders/wo%2F1": { status: 200, body: record() },
    "/v1/workorders/wo%2F1/timeline": {
      status: 200,
      body: { work_order_id: "wo/1", source: "audit", events: [{ type: "agent.completed", at: "t", attrs: { cost_usd: 1 } }] },
    },
  });
  const api = createApi(f);
  assert.equal((await api.getWorkOrder("wo/1")).work_order.id, "wo-1");
  const tl = await api.getTimeline("wo/1");
  assert.deepEqual(tl.events[0].attrs, { cost_usd: "1" });
});

// spec: S41-4
test("system maps kill switch and components", async () => {
  const f = fakeFetch({
    "/v1/system": {
      status: 200,
      body: {
        kill_switch: [{ work_class: "bugfix", killed: true, reason: "r" }],
        components: [{ name: "temporal", ok: false, detail: "down" }],
      },
    },
  });
  const s = await createApi(f).getSystem();
  assert.equal(s.kill_switch[0].killed, true);
  assert.equal(s.components[0].ok, false);
});

// spec: S41-6
test("errors carry status and the server message", async () => {
  const f = fakeFetch({
    "/v1/workorders/x": { status: 404, body: { error: "work order not found" } },
    "/v1/system": { status: 500, notJson: true },
    "/v1/workorders": { status: 400, body: { error: "unknown status" } },
  });
  const api = createApi(f);
  await assert.rejects(api.getWorkOrder("x"), (e) => e instanceof ApiError && e.status === 404 && e.message === "work order not found");
  await assert.rejects(api.getSystem(), (e) => e.status === 500 && /HTTP 500/.test(e.message));
  await assert.rejects(api.listWorkOrders({}), (e) => e.status === 400 && e.message === "unknown status");
});

// spec: S41-6
test("a network failure and a wrong shape are API errors with status 0", async () => {
  const f = fakeFetch({ "/v1/system": new TypeError("failed to fetch"), "/v1/workorders": { status: 200, body: { nope: 1 } } });
  const api = createApi(f);
  await assert.rejects(api.getSystem(), (e) => e.status === 0 && /Cannot reach/.test(e.message));
  await assert.rejects(api.listWorkOrders({}), (e) => e.status === 0);
});

// spec: S41-8
test("the client only ever asks for same-origin /v1 paths", async () => {
  const f = fakeFetch({ "/v1/workorders": { status: 200, body: { items: [], temporal_visibility: "ok" } } });
  await createApi(f).listWorkOrders({});
  for (const c of f.calls) assert.match(c.url, /^\/v1\//);
});
