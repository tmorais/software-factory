import { test } from "node:test";
import assert from "node:assert/strict";
import { ApiError } from "../dist/js/api.js";
import { fleetView, workOrderView, systemView, errorView, notFoundView, filterForm } from "../dist/js/views.js";
import { findAll, textOf } from "../dist/js/vnode.js";
import { summary, record } from "./helpers.mjs";

const ok = (data) => ({ ok: true, data });
const err = (status, message) => ({ ok: false, error: new ApiError(status, message) });
const rows = (v) => findAll(v, (e) => e.tag === "tbody").flatMap((b) => b.children);
const emptyTl = { work_order_id: "wo-1", source: "audit", events: [] };

// spec: S41-1
test("fleet renders one row per Work Order with a deep link", () => {
  const v = fleetView({}, ok({ items: [summary(), summary({ id: "wo-2", status: "landed" })], temporal_visibility: "ok" }));
  assert.equal(rows(v).length, 2);
  const links = findAll(v, (e) => e.tag === "a" && /workorders/.test(e.attrs.href ?? "")).map((a) => a.attrs.href);
  assert.deepEqual(links, ["#/workorders/wo-1", "#/workorders/wo-2"]);
  const t = textOf(v);
  for (const s of ["acme/api", "bugfix", "A3", "running", "RUNNING", "2026-12-13 10:00:00 UTC"]) assert.ok(t.includes(s), s);
});

// spec: S41-1
test("fleet says when run status is unavailable", () => {
  const v = fleetView({}, ok({ items: [summary({ temporal: undefined })], temporal_visibility: "unavailable: dial error" }));
  assert.match(textOf(v), /Run status is unavailable: unavailable: dial error/);
});

// spec: S41-2
test("filters show the current values and the Older link carries them", () => {
  const q = { status: "running", class: "bugfix", repo: "acme/api", limit: "20" };
  const v = fleetView(q, ok({ items: [summary()], next_cursor: "c2", temporal_visibility: "ok" }));
  const selected = findAll(v, (e) => e.tag === "option" && e.attrs.selected === true).map((o) => o.attrs.value);
  assert.deepEqual(selected, ["running", "bugfix", "20"]);
  assert.equal(findAll(v, (e) => e.tag === "input")[0].attrs.value, "acme/api");
  const older = findAll(v, (e) => e.tag === "a" && e.attrs.rel === "next")[0];
  assert.equal(older.attrs.href, "#/?status=running&class=bugfix&repo=acme%2Fapi&limit=20&cursor=c2");
});

// spec: S41-2
test("no Older link on the last page, a Newest link when a cursor is set", () => {
  const v = fleetView({ status: "running", cursor: "c1" }, ok({ items: [summary()], temporal_visibility: "ok" }));
  assert.equal(findAll(v, (e) => e.attrs.rel === "next").length, 0);
  const newest = findAll(v, (e) => e.tag === "a" && textOf(e) === "Newest")[0];
  assert.equal(newest.attrs.href, "#/?status=running");
});

// spec: S41-2
test("an unknown filter value from the URL stays visible in the form", () => {
  const f = filterForm({ status: "weird" });
  assert.equal(findAll(f, (e) => e.tag === "option" && e.attrs.value === "weird" && e.attrs.selected === true).length, 1);
});

// spec: S41-3
test("the Work Order page shows the record and the timeline in order", () => {
  const tl = {
    work_order_id: "wo-1",
    source: "audit",
    events: [
      { type: "agent.started", at: "2026-12-13T09:01:00Z", attrs: { model: "m" } },
      { type: "pr.opened", at: "2026-12-13T09:02:00Z", sha: "0123456789abcdef", attrs: { pr: "7", a: "b" } },
    ],
  };
  const v = workOrderView("wo-1", ok(record()), ok(tl));
  const t = textOf(v);
  const want = ["wo-1", "awaiting-human", "risk above ceiling", "$1.50 of $5.00", "factory/wo-1", "abc123", "medium", "acme/api", "bugfix", "A3", "low", "agent-x"];
  for (const s of want) assert.ok(t.includes(s), s);
  assert.ok(t.indexOf("agent.started") < t.indexOf("pr.opened"));
  assert.ok(t.includes("0123456789ab"));
  const pr = findAll(v, (e) => e.tag === "a" && /github/.test(e.attrs.href ?? ""))[0];
  assert.equal(pr.attrs.href, "https://github.com/acme/api/pull/7");
});

// spec: S222-4
test("run spend says local token prices are nominal", () => {
  assert.match(textOf(workOrderView("wo-1", ok(record()), ok(emptyTl))), /local model tokens are priced at a nominal rate, not money billed/);
});

// spec: S41-3
test("an empty timeline explains why", () => {
  const unavailable = textOf(workOrderView("wo-1", ok(record()), ok({ ...emptyTl, source: "unavailable" })));
  assert.match(unavailable, /audit read path is unavailable/);
  assert.match(textOf(workOrderView("wo-1", ok(record()), ok(emptyTl))), /No audit events recorded yet/);
  assert.match(textOf(workOrderView("wo-1", ok(record()), err(500, "boom"))), /Timeline unavailable: boom/);
});

// spec: S41-3
test("a record without live run state still renders", () => {
  const r = record();
  delete r.run;
  assert.match(textOf(workOrderView("wo-1", ok(r), ok(emptyTl))), /Live run state is not available/);
});

// spec: S41-4
test("system shows kill switch and health", () => {
  const v = systemView(
    ok({
      kill_switch: [
        { work_class: "bugfix", killed: true, reason: "incident" },
        { work_class: "feature", killed: false },
        { work_class: "migration", killed: true, error: "flag unreadable" },
      ],
      components: [{ name: "temporal", ok: true }, { name: "agent", ok: false, detail: "HTTP 503" }],
    }),
  );
  const t = textOf(v);
  for (const s of ["bugfix", "killed", "incident", "active", "flag unreadable", "temporal", "OK", "failing", "HTTP 503"]) assert.ok(t.includes(s), s);
});

// spec: S41-6
test("error states say what failed, offer retry, and are never blank", () => {
  const t = errorView(new ApiError(404, "work order not found"), "Work Order");
  assert.match(textOf(t), /Work Order not found/);
  assert.equal(findAll(t, (e) => e.attrs["data-action"] === "retry").length, 1);
  assert.equal(findAll(t, (e) => e.attrs.role === "alert").length, 1);
  assert.match(textOf(fleetView({}, err(0, "Cannot reach the factory API"))), /Cannot reach the factory API/);
  assert.match(textOf(systemView(err(502, "Request failed (HTTP 502)"))), /Could not load system/);
  assert.match(textOf(notFoundView()), /Page not found/);
});

// spec: S41-6
test("a rejected filter keeps the form on screen", () => {
  const v = fleetView({ status: "bogus" }, err(400, "unknown status"));
  assert.equal(findAll(v, (e) => e.tag === "form").length, 1);
  assert.match(textOf(v), /unknown status/);
});

// spec: S41-6
test("empty states differ for no data and no match", () => {
  assert.match(textOf(fleetView({}, ok({ items: [], temporal_visibility: "ok" }))), /No Work Orders yet/);
  assert.match(textOf(fleetView({ status: "failed" }, ok({ items: [], temporal_visibility: "ok" }))), /No Work Orders match these filters/);
  assert.match(textOf(systemView(ok({ kill_switch: [], components: [] }))), /No kill-switch state reported/);
});

// spec: S41-11
test("tables have captions and header scopes, controls have labels, status is text", () => {
  const v = fleetView({}, ok({ items: [summary()], temporal_visibility: "ok" }));
  assert.equal(findAll(v, (e) => e.tag === "caption").length, 1);
  assert.ok(findAll(v, (e) => e.tag === "th").every((th) => th.attrs.scope === "col" || th.attrs.scope === "row"));
  const labels = new Set(findAll(v, (e) => e.tag === "label").map((l) => l.attrs.for));
  for (const c of findAll(v, (e) => e.tag === "input" || e.tag === "select")) assert.ok(labels.has(c.attrs.id), `label for ${c.attrs.id}`);
  const h1 = findAll(v, (e) => e.tag === "h1");
  assert.equal(h1.length, 1);
  assert.equal(h1[0].attrs.id, "view-heading");
  const badge = findAll(v, (e) => (e.attrs.class ?? "").startsWith("badge"))[0];
  assert.equal(textOf(badge), "running", "state is conveyed by text, not colour only");
});

test("fleet budget and detail policy metadata omit sensitive values", () => { // spec: S96-1
  const item = summary({ budget_max_usd: 40 });
  assert.match(textOf(fleetView({}, ok({ items: [item], temporal_visibility: "ok" }))), /\$40.00/);
  const rec = record();
  rec.work_order.policy.budget.tier = "small";
  rec.work_order.policy.forbidden_paths = ["secret-path"];
  rec.work_order.plan = { verification_command: "secret-command" };
  rec.work_order.tenant = { org: "payments", team: "ledger", project: "widget" };
  rec.run.status = "running";
  const text = textOf(workOrderView("wo-1", ok(rec), ok({ source: "audit", events: [] })));
  for (const value of ["running", "awaiting-human", "small", "30%", "Configured", "payments / ledger / widget"]) {
    assert.ok(text.includes(value), value);
  }
  assert.doesNotMatch(text, /secret-/);
});

test("check time and local diagnostic destinations", () => { // spec: S96-2
  const temporal_ui = "http://localhost:8233";
  const temporal_url = temporal_ui + "/namespaces/default/workflows/wo-1";
  const jaeger_url = "http://localhost:16686/search?lookback=7d&service=factory-agent&tags=%7B%22factory.work_order_id%22%3A%22wo-1%22%7D";
  const sys = systemView(ok({ checked_at: "2026-01-01T00:00:00Z", temporal_ui, kill_switch: [], components: [] }));
  assert.match(textOf(sys), /Checked.*2026-01-01/);
  const links = (view) => findAll(view, (n) => n.tag === "a").map((n) => n.attrs.href);
  assert.ok(links(sys).includes(temporal_ui));
  const detail = (urls) => links(workOrderView("wo-1", ok(record(urls)), ok({ source: "audit", events: [] })));
  const good = detail({ temporal_url, jaeger_url });
  assert.ok(good.includes(temporal_url) && good.includes(jaeger_url));
  assert.deepEqual(detail({ temporal_url: temporal_url + "?secret", jaeger_url: jaeger_url + "&token=x" }), detail({}));
  // spec: S298-14. The self-hosting profile sends no Temporal link: both views render without one.
  const none = systemView(ok({ checked_at: "2026-01-01T00:00:00Z", kill_switch: [], components: [] }));
  assert.match(textOf(none), /Checked.*2026-01-01/);
  assert.ok(![...links(none), ...detail({})].some((href) => href.includes(":8233")));
});

test("keyboard users can scroll the narrow fleet", () => { // spec: S96-3
  const view = fleetView({}, ok({ items: [summary()], temporal_visibility: "ok" }));
  const results = findAll(view, (n) => n.attrs?.role === "region");
  assert.equal(results[0].attrs.tabindex, 0);
});
