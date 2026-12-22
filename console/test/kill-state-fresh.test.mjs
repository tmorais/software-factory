// Fail-closed class rows and a fresh System view. Spec: docs/specs/223-console-kill-state-fresh.md
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createApi } from "../dist/js/api.js";
import { systemView } from "../dist/js/views.js";
import { findAll, textOf } from "../dist/js/vnode.js";
import { fakeFetch } from "./helpers.mjs";

const decode = async (kill_switch, self_hosting_kill = { killed: false }) =>
  createApi(fakeFetch({ "/v1/system": { status: 200, body: { kill_switch, self_hosting_kill, components: [] } } }))
    .getSystem();

const view = (sys, stale) => systemView({ ok: true, data: sys }, stale);
const raw = (...kill_switch) => ({ kill_switch, self_hosting_kill: { killed: false }, components: [] });

/** [target, state, detail] of each class row. */
const rows = (v) => {
  const table = findAll(v, (e) => e.tag === "table")
    .find((t) => textOf(findAll(t, (e) => e.tag === "caption")[0]) === "Kill-switch state per work class");
  return findAll(table, (e) => e.tag === "tr").slice(1).map((tr) => tr.children.map((c) => textOf(c)));
};

const BAD = [
  {}, { killed: "false" }, { killed: "true" }, { killed: 0 }, { killed: null },
  { killed: false, error: "" }, { killed: false, error: null }, { killed: false, error: 0 }, { killed: false, error: "x" }, { killed: false, error: {} },
];

// spec: S223-1
test("a class row is active only for killed:false without an error key", async () => {
  const good = await decode([{ work_class: "bugfix", killed: false }, { work_class: "cve", killed: true, reason: "drill" }]);
  assert.deepEqual(rows(view(good)), [["bugfix", "active", ""], ["cve", "killed", "drill"]]);
  for (const bad of BAD) {
    const sys = await decode([{ work_class: "bugfix", ...bad }]);
    assert.equal(sys.kill_switch[0].killed, true, JSON.stringify(bad));
    const [[, state, detail]] = rows(view(sys));
    assert.equal(state, "killed", JSON.stringify(bad));
    assert.match(detail, /^State unknown: ./, JSON.stringify(bad));
  }
});

// spec: S223-2
test("bad values given straight to the view are killed with a reason", () => {
  for (const bad of BAD) {
    const [[, state, detail]] = rows(view(raw({ work_class: "bugfix", ...bad })));
    assert.equal(state, "killed", JSON.stringify(bad));
    assert.match(detail, /^State unknown: ./, JSON.stringify(bad));
    assert.doesNotMatch(detail, /null|undefined|\[object/, JSON.stringify(bad));
  }
});

// spec: S223-3
test("a malformed row is kept and shown as unknown", async () => {
  const sys = await decode([null, "active", [], { work_class: "cve" }]);
  const unknown = ["killed", "State unknown: missing or malformed value"];
  assert.deepEqual(rows(view(sys)), [
    ["unknown class", ...unknown], ["unknown class", ...unknown], ["unknown class", ...unknown], ["cve", ...unknown],
  ]);
});

// spec: S223-4
test("the System view polls and refreshes on the all signal only", () => {
  const src = readFileSync("src/components.ts", "utf8");
  const cls = src.match(/class SfSystem[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.match(cls, /pollMs = SYSTEM_POLL_MS/);
  assert.match(src, /const SYSTEM_POLL_MS = 30000;/);
  assert.match(cls, /return signal === "all";/);
});

// spec: S223-5
test("data sits in the live region, the heading outside, with nothing that re-announces", () => {
  for (const sys of [raw({ work_class: "bugfix", killed: false }), raw()]) {
    const v = view(sys);
    const regions = findAll(v, (e) => e.attrs["data-live"] !== undefined);
    assert.equal(regions.length, 1);
    assert.match(textOf(regions[0]), /Kill switch/);
    assert.equal(findAll(regions[0], (e) => e.tag === "h1").length, 0);
    assert.equal(findAll(v, (e) => e.tag === "h1").length, 1);
    assert.equal(findAll(v, (e) => ["status", "alert"].includes(e.attrs.role) || "aria-live" in e.attrs).length, 0);
  }
});

// spec: S223-6
test("after a failed refresh nothing reads active and an alert says so", async () => {
  const sys = await decode([{ work_class: "bugfix", killed: false }]);
  const v = view(sys, true);
  assert.doesNotMatch(textOf(v), /\bactive\b/);
  assert.equal(findAll(v, (e) => e.attrs.class === "badge status-landed").length, 0);
  assert.deepEqual(rows(v), [["bugfix", "killed", "State unknown: could not be refreshed"]]);
  const alerts = findAll(v, (e) => e.attrs.role === "alert");
  assert.equal(alerts.length, 1);
  assert.match(textOf(alerts[0]), /Could not refresh/);
});

// spec: S223-6
test("the stale render replaces the screen once, on failure", () => {
  const src = readFileSync("src/components.ts", "utf8");
  assert.match(src, /if \(this\.stale !== undefined\) this\.patch\(this\.stale\);\s+this\.stale = undefined;/);
  assert.match(src, /const stale = result\.ok \? systemView\(result, true\) : undefined;/);
});

// spec: S223-7
test("a hung system request is aborted and reported as failed", async (t) => {
  let ms;
  const abort = new AbortController();
  t.mock.method(AbortSignal, "timeout", (n) => { ms = n; return abort.signal; });
  const api = createApi((_url, init) => new Promise((_resolve, reject) => {
    init.signal.addEventListener("abort", () => reject(new Error("aborted")));
  }));
  const pending = api.getSystem();
  abort.abort();
  await assert.rejects(pending, (e) => e.status === 0);
  assert.equal(ms, 4500);
});
