import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  COALESCE_MS, POLL_MS, canPatch, RETRY_MS, Digest, LiveChannel, Reconciler, diffSigs, nextFocus, parseStatus, stripText, touches, updatedText,
} from "../dist/js/live.js";
import { fleetView } from "../dist/js/views.js";
import { findAll, textOf, toDom } from "../dist/js/vnode.js";
import { fakeDoc } from "./helpers.mjs";

class FakeClock {
  now = 0; seq = 0; timers = new Map();
  setTimer = (fn, ms) => { const id = ++this.seq; this.timers.set(id, { at: this.now + ms, fn }); return id; };
  clearTimer = (id) => { this.timers.delete(id); };
  tick(ms) {
    const end = this.now + ms;
    for (;;) {
      const next = [...this.timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at || a[0] - b[0])[0];
      if (!next) break;
      this.now = next[1].at; this.timers.delete(next[0]); next[1].fn();
    }
    this.now = end;
  }
}
class FakeSource {
  readyState = 0; handlers = {}; closed = false;
  addEventListener(t, fn) { (this.handlers[t] ??= []).push(fn); }
  close() { this.closed = true; this.readyState = 2; }
  emit(t, data) { for (const fn of this.handlers[t] ?? []) fn({ data }); }
  open() { this.readyState = 1; this.emit("open"); }
}
function harness() {
  const clock = new FakeClock(); const sources = []; const states = []; const signals = [];
  const ch = new LiveChannel({
    setTimer: clock.setTimer, clearTimer: clock.clearTimer,
    open: (url) => { assert.equal(url, "/v1/events"); const s = new FakeSource(); sources.push(s); return s; },
    onState: (s) => states.push(s),
    onSignal: (s) => signals.push(s),
  });
  return { clock, sources, states, signals, ch };
}
const ev = (id) => JSON.stringify({ id, repo: "acme/api", status: "running", prompt: "SECRET" });

test("S92-1 open, status and resync reconcile", () => { // spec: S92-1
  const { clock, sources, states, signals, ch } = harness();
  ch.start();
  assert.deepEqual(states, ["connecting"]);
  sources[0].open();
  assert.deepEqual(states, ["connecting", "live"]);
  assert.deepEqual(signals, ["all"]); // immediate, no wait
  sources[0].emit("status", ev("wo-1"));
  assert.equal(signals.length, 1);
  clock.tick(COALESCE_MS);
  assert.deepEqual([...signals[1]], ["wo-1"]);
  sources[0].emit("resync", "{}");
  clock.tick(COALESCE_MS);
  assert.equal(signals[2], "all");
  sources[0].emit("status", "not json");
  clock.tick(COALESCE_MS);
  assert.equal(signals[3], "all");
  assert.equal(parseStatus(undefined), undefined);
  assert.equal(parseStatus("[1]"), undefined);
  assert.equal(parseStatus('{"id":""}'), undefined);
  ch.stop();
});

test("S92-2 a burst is one signal; a filtered exit is only absence", () => { // spec: S92-2
  const { clock, sources, signals, ch } = harness();
  ch.start(); sources[0].open(); signals.length = 0;
  for (let i = 0; i < 50; i++) sources[0].emit("status", ev(`wo-${i % 3}`));
  clock.tick(COALESCE_MS - 1);
  assert.equal(signals.length, 0);
  clock.tick(1);
  assert.equal(signals.length, 1);
  assert.deepEqual([...signals[0]].sort(), ["wo-0", "wo-1", "wo-2"]);
  // an "all" in the window wins over ids
  sources[0].emit("status", ev("wo-9")); sources[0].emit("resync", "");
  clock.tick(COALESCE_MS);
  assert.equal(signals.at(-1), "all");
  // the fleet view built for a snapshot that no longer holds wo-1 simply has no such row
  const page = (ids) => ({ ok: true, data: { items: ids.map((id) => ({ id, repo: "r/r", work_class: "bugfix", autonomy_level: "A3", status: "running", updated_at: "2026-12-18T10:00:00Z" })), next_cursor: "c2" } });
  const q = { status: "running", limit: "20", cursor: "c1" };
  const v = fleetView(q, page(["wo-0"]));
  assert.ok(!textOf(v).includes("wo-1"));
  assert.ok(findAll(v, (e) => e.tag === "a" && /cursor=c2/.test(e.attrs?.href ?? "")).length === 1);
  ch.stop();
});

test("S92-3 detail refetches only its own Work Order", () => { // spec: S92-3
  assert.equal(touches(new Set(["wo-2"]), "wo-1"), false);
  assert.equal(touches(new Set(["wo-2", "wo-1"]), "wo-1"), true);
  assert.equal(touches("all", "wo-1"), true);
});

test("S92-4 a stale response never overwrites a newer one", async () => { // spec: S92-4
  const clock = new FakeClock(); const applied = []; const results = []; const waits = [];
  const r = new Reconciler({
    setTimer: clock.setTimer, clearTimer: clock.clearTimer, retryMs: 5000,
    fetch: () => new Promise((res) => waits.push(res)),
    apply: (v) => applied.push(v), onResult: (ok) => results.push(ok),
  });
  const a = r.trigger(); const b = r.trigger();
  waits[1]({ ok: true, value: "new" }); await b;
  waits[0]({ ok: true, value: "old" }); await a;
  assert.deepEqual(applied, ["new"]);
  // navigation discards an in-flight response
  const c = r.trigger(); r.cancel(); waits[2]({ ok: true, value: "late" }); await c;
  assert.deepEqual(applied, ["new"]);
  // failure keeps old data, reports, retries; cancel stops the retry
  const d = r.trigger(); waits[3]({ ok: false }); await d;
  assert.deepEqual(results, [true, false]);
  assert.equal(clock.timers.size, 1);
  clock.tick(5000); assert.equal(waits.length, 5);
  waits[4]({ ok: true, value: "healed" }); await Promise.resolve(); await Promise.resolve();
  assert.deepEqual(applied, ["new", "healed"]);
  const e = r.trigger(); waits[5]({ ok: false }); await e;
  r.cancel(); assert.equal(clock.timers.size, 0);
  // a throwing fetch counts as failure
  const t = new Reconciler({ setTimer: clock.setTimer, clearTimer: clock.clearTimer, retryMs: 1, fetch: () => Promise.reject(new Error("x")), apply: () => assert.fail(), onResult: (ok) => results.push(ok) });
  await t.trigger(); t.cancel();
  assert.equal(results.at(-1), false);
});

test("S92-5 disconnect shows stale state, polls and recovers", () => { // spec: S92-5
  const { clock, sources, states, signals, ch } = harness();
  ch.start(); sources[0].open(); signals.length = 0;
  sources[0].readyState = 0; sources[0].emit("error"); // the browser is retrying by itself
  assert.equal(states.at(-1), "reconnecting");
  sources[0].open(); // a reconnect reconciles, because events may have been lost
  assert.equal(states.at(-1), "live"); assert.equal(signals.at(-1), "all");
  signals.length = 0;
  sources[0].readyState = 2; sources[0].emit("error"); // 503 or 400: the browser gave up
  assert.equal(states.at(-1), "unavailable"); assert.ok(sources[0].closed);
  clock.tick(POLL_MS - 1); assert.deepEqual(signals, []); assert.equal(sources.length, 1);
  clock.tick(1); assert.deepEqual(signals, ["all"]); // polling every 5 s while unavailable
  assert.equal(sources.length, 2); // and a fresh stream after the first backoff
  const fresh = sources.at(-1); assert.notEqual(fresh, sources[0]);
  clock.tick(POLL_MS); assert.equal(signals.length, 2); // still polling until the new stream opens
  signals.length = 0;
  fresh.open();
  assert.equal(states.at(-1), "live"); assert.deepEqual(signals, ["all"]);
  clock.tick(POLL_MS * 3); assert.equal(signals.length, 1); // polling stopped
  sources[0].readyState = 2; sources[0].emit("error"); // late error on the dead stream
  assert.equal(states.at(-1), "live");
  ch.stop();
  assert.equal(clock.timers.size, 0); assert.ok(fresh.closed);
  fresh.emit("status", ev("x")); clock.tick(5000); // events after stop are ignored
  assert.equal(signals.length, 1);
});

test("S92-5 repeated failure backs off and a stale cursor gets a fresh stream", () => { // spec: S92-5
  const { clock, sources, states, ch } = harness();
  ch.start();
  for (let i = 0; i < 5; i++) {
    const s = sources.at(-1);
    s.readyState = 2; s.emit("error");
    const n = sources.length;
    clock.tick(RETRY_MS[Math.min(i, RETRY_MS.length - 1)] - 1);
    assert.equal(sources.length, n, `no retry before backoff ${i}`);
    clock.tick(1);
    assert.equal(sources.length, n + 1);
  }
  assert.equal(states.filter((s) => s === "unavailable").length, 5);
  ch.stop();
});

test("S92-6 focus follows the same link, then a neighbour", () => { // spec: S92-6
  assert.equal(nextFocus(["a", "b", "c"], "b", ["a", "b"]), "b");
  assert.equal(nextFocus(["a", "b", "c"], "b", ["a", "c"]), "c");
  assert.equal(nextFocus(["a", "b", "c"], "c", ["a", "b"]), "b");
  assert.equal(nextFocus(["a", "b"], "b", []), undefined);
  assert.equal(nextFocus(["a"], "z", ["a"]), undefined);
});

test("S92-7 only changed rows are marked and the region is separate from the form", () => { // spec: S92-7
  const prev = new Map([["a", "running|1"], ["b", "running|1"], ["gone", "x"]]);
  const next = new Map([["a", "landed|2"], ["b", "running|1"], ["new", "y"]]);
  assert.deepEqual([...diffSigs(prev, next)].sort(), ["a", "gone", "new"]);
  const item = (id) => ({ id, repo: "r/r", work_class: "bugfix", autonomy_level: "A3", status: "running", updated_at: "2026-12-18T10:00:00Z" });
  const v = fleetView({}, { ok: true, data: { items: [item("a"), item("b")], next_cursor: "" } }, new Set(["a"]));
  const badges = findAll(v, (e) => e.tag === "span" && /\bupdated\b/.test(e.attrs?.class ?? ""));
  assert.equal(badges.length, 1); assert.equal(textOf(badges[0]), "updated");
  const region = findAll(v, (e) => e.attrs?.["data-live"] !== undefined);
  assert.equal(region.length, 1);
  assert.equal(findAll(region[0], (e) => e.tag === "form").length, 0);
  assert.equal(findAll(v, (e) => e.tag === "form").length, 1);
  assert.equal(findAll(region[0], (e) => e.tag === "caption" && e.attrs?.tabindex === -1).length, 1);
});

test("S92-8 strip text is plain words and a burst is one digest", () => { // spec: S92-8
  const t = Date.UTC(2026, 11, 18, 10, 30, 5);
  assert.match(stripText({ state: "live", staleSince: undefined, lastSynced: t, refreshFailed: false }).state, /^Live\.$/);
  assert.equal(stripText({ state: "live", staleSince: undefined, lastSynced: t, refreshFailed: false }).synced, "Last synced 10:30:05 UTC");
  assert.match(stripText({ state: "live", staleSince: undefined, lastSynced: t, refreshFailed: true }).state, /last refresh failed/);
  assert.match(stripText({ state: "reconnecting", staleSince: t, lastSynced: t, refreshFailed: false }).state, /Reconnecting.*Stale since 10:30:05 UTC/);
  assert.match(stripText({ state: "unavailable", staleSince: t, lastSynced: t, refreshFailed: false }).state, /unavailable, refreshing every 5 seconds/);
  assert.equal(stripText({ state: "connecting", staleSince: undefined, lastSynced: undefined, refreshFailed: false }).synced, "Not synced yet");
  assert.equal(updatedText(1), "1 work order updated"); assert.equal(updatedText(3), "3 work orders updated");
  const clock = new FakeClock(); const said = [];
  const d = new Digest(clock, 2000, (s) => said.push(s));
  d.add(1); clock.tick(1500); d.add(2); d.add(0); clock.tick(1999); assert.deepEqual(said, []);
  clock.tick(1); assert.deepEqual(said, ["3 work orders updated"]);
  d.add(1); d.stop(); clock.tick(5000); assert.equal(said.length, 1);
});

test("S92-9 same-origin, read-only", () => { // spec: S92-9
  const caddy = readFileSync("../deploy/docker/console/Caddyfile", "utf8");
  assert.match(caddy.match(/Content-Security-Policy\s+"([^"]+)"/)?.[1] ?? "", /connect-src 'self'(;|$)/);
  const js = readFileSync("dist/js/components.js", "utf8");
  assert.deepEqual([...js.matchAll(/new EventSource\(([^)]*)\)/g)].map((m) => m[1]), ["url"]);
  assert.doesNotMatch(js, /method:\s*["'](POST|PUT|PATCH|DELETE)/i);
  assert.doesNotMatch(readFileSync("dist/js/live.js", "utf8"), /(?<![.\w])fetch\(|XMLHttpRequest|new EventSource/); // live.ts is injected
});

test("S92-7 the live region and focus target survive toDom; recovery from an error replaces the whole view", () => { // spec: S92-7
  const item = { id: "a", repo: "r/r", work_class: "bugfix", autonomy_level: "A3", status: "running", updated_at: "2026-12-18T10:00:00Z" };
  const dom = toDom(fakeDoc, fleetView({}, { ok: true, data: { items: [item], next_cursor: "" } }));
  const all = []; const walk = (n) => { all.push(n); (n.children ?? []).forEach(walk); };
  walk(dom);
  assert.equal(all.filter((n) => n.attrs?.["data-live"] === "").length, 1);
  assert.equal(all.filter((n) => n.tag === "caption" && n.attrs?.tabindex === "-1").length, 1);
  assert.equal(canPatch(true, true, true), true);
  assert.equal(canPatch(false, true, true), false); // the last render was an error: heading and title are its
  assert.equal(canPatch(true, false, true), false);
  assert.equal(canPatch(true, true, false), false);
});
