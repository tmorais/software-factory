import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi, ApiError } from "../dist/js/api.js";
import { overviewView, fmtDuration } from "../dist/js/views.js";
import { parseHash, linkTo } from "../dist/js/router.js";
import { findAll, textOf, toDom } from "../dist/js/vnode.js";
import { readFileSync } from "node:fs";
import { fakeDoc, fakeFetch, walk } from "./helpers.mjs";

const ok = (data) => ({ ok: true, data });
const rate = (value, sample, reason = "") => ({ value, sample, reason });
const stats = (o = {}) => ({
  window: "24h0m0s",
  since: "2026-12-17T10:00:00Z",
  until: "2026-12-18T10:00:00Z",
  total: 2,
  truncated: false,
  by_status: { landed: 1, running: 1 },
  by_work_class: { bugfix: 2 },
  terminal: 1,
  land_rate: rate(1, 1),
  auto_fix_rate: rate(0, 1),
  duration: { p50: 125, p90: 125, sample: 1, reason: "" },
  spend: { agent_usd: 0.42, sample: 1, reason: "" },
  ...o,
});
// A wire body is what the server sends; the client maps it to the model above.
const wire = (o = {}) => {
  const s = stats(o);
  const { duration, ...rest } = s;
  return { ...rest, duration_seconds: duration };
};
const text = (st) => textOf(overviewView(ok(st)));
const statsApi = (body, status = 200) => createApi(fakeFetch({ "/v1/stats?window=24h": { status, body } }));

// spec: S94-1
test("one landed and one pending order: total 2, land-rate sample 1", async () => {
  const f = fakeFetch({ "/v1/stats?window=24h": { status: 200, body: wire() } });
  const st = await createApi(f).getStats();
  assert.equal(f.calls[0].url, "/v1/stats?window=24h");
  const v = overviewView(ok(st));
  const t = textOf(v);
  assert.match(t, /Updated in window 2 Work Orders last updated/);
  assert.match(t, /Land rate 100% Sample: 1 terminal Work Order/);
  const tables = findAll(v, (e) => e.tag === "table");
  assert.equal(tables.length, 2);
  const status = textOf(tables[0]);
  assert.match(status, /landed 1/);
  assert.match(status, /running 1/);
  assert.match(status, /accepted 0/, "statuses with no orders are a measured zero");
  assert.match(status, /Total 2/);
});

// spec: S94-2
test("unknown, zero and truncation are distinct", () => {
  const empty = text(
    stats({
      total: 0,
      terminal: 0,
      by_status: {},
      by_work_class: {},
      land_rate: rate(null, 0, "no terminal Work Orders in window"),
      auto_fix_rate: rate(null, 0, "audit sink unavailable"),
      duration: { p50: null, p90: null, sample: 0, reason: "no terminal Work Orders with a creation time in window" },
      spend: { agent_usd: null, sample: 0, reason: "audit sink unavailable" },
    }),
  );
  assert.match(empty, /No Work Orders were updated in this window/);
  assert.match(empty, /Land rate Unavailable: no terminal Work Orders in window/);
  assert.match(empty, /Auto-Fix incidence Unavailable: audit sink unavailable/);
  assert.match(empty, /Duration p50 Unavailable/);
  assert.doesNotMatch(empty, /0%|\$0|0s/, "an unknown figure is never rendered as zero");

  const zero = text(stats({ land_rate: rate(0, 3), auto_fix_rate: rate(0, 3), spend: { agent_usd: 0, sample: 3, reason: "" } }));
  assert.match(zero, /Land rate 0% Sample: 3 terminal Work Orders/);
  assert.match(zero, /Agent spend \(sampled\) \$0\.00 Sample: 3 terminal Work Orders/);

  assert.doesNotMatch(text(stats()), /Truncated/);
  assert.match(text(stats({ truncated: true })), /Truncated: .*only the newest/);
});

// spec: S94-2
test("a partial or odd response is mapped, not trusted", async () => {
  const st = await statsApi({
    total: 3,
    by_status: { landed: 2, bogus: -1, odd: "x" },
    land_rate: { value: 7, sample: "x" },
    spend: { agent_usd: "1.5" },
  }).getStats();
  assert.deepEqual(st.by_status, { landed: 2 });
  assert.equal(st.land_rate.value, null, "out of range is unknown");
  assert.equal(st.land_rate.sample, 0);
  assert.equal(st.spend.agent_usd, null);
  assert.equal(st.duration.p50, null);
  assert.equal(st.truncated, false);
  const t = textOf(overviewView(ok(st)));
  assert.match(t, /Land rate Unavailable/);
  assert.match(t, /Agent spend \(sampled\) Unavailable/);
});

// spec: S94-3
test("agent spend is labelled as a sampled lower bound and never as total cost", () => {
  const t = text(stats({ spend: { agent_usd: 12.5, sample: 4, reason: "" } }));
  assert.match(t, /Agent spend \(sampled\) \$12\.50 Sample: 4 terminal Work Orders/);
  assert.match(t, /Lower bound, not total cost/);
  assert.match(t, /Excludes Auto-Fix attempts.*outside the sample/);
  assert.doesNotMatch(t, /Total cost\b|Spend\$/);
  assert.match(text(stats({ spend: { agent_usd: null, sample: 0, reason: "audit read failed" } })), /sampled\) Unavailable: audit read failed/);
});

// spec: S222-4
test("sampled agent spend says local token prices are nominal", () => {
  const t = text(stats({ spend: { agent_usd: 0.42, sample: 1, reason: "" } }));
  assert.match(t, /local model tokens are priced at a nominal rate, not money billed/);
});

// spec: S94-4
test("durations read in human units", () => {
  assert.equal(fmtDuration(45), "45s");
  assert.equal(fmtDuration(725), "12m 5s");
  assert.equal(fmtDuration(7380), "2h 3m");
  assert.equal(fmtDuration(93600), "1d 2h");
  assert.equal(fmtDuration(0), "0s");
  const t = text(stats({ duration: { p50: 45, p90: 7380, sample: 5, reason: "" } }));
  assert.match(t, /Duration p50 45s Sample: 5 terminal Work Orders/);
  assert.match(t, /Duration p90 2h 3m Sample: 5/);
});

// spec: S94-5
test("a failed or malformed stats request shows the error state with Retry", async () => {
  const bad = await statsApi({ nope: 1 }).getStats().catch((e) => e);
  assert.ok(bad instanceof ApiError);
  assert.equal(bad.status, 0);
  const down = await statsApi({ error: "store unavailable" }, 500).getStats().catch((e) => e);
  assert.equal(down.status, 500);
  const v = overviewView({ ok: false, error: down });
  assert.match(textOf(v), /Could not load overview/);
  assert.match(textOf(v), /store unavailable/);
  assert.equal(findAll(v, (e) => e.attrs["data-action"] === "retry").length, 1);
});

// spec: S94-5
test("hostile API strings stay text nodes", () => {
  const XSS = "<img src=x onerror=alert(1)>";
  const t = toDom(
    fakeDoc,
    overviewView(ok(stats({ by_status: { [XSS]: 1 }, by_work_class: { [XSS]: 1 }, land_rate: rate(null, 0, XSS) }))),
  );
  let hostile = 0;
  walk(t, (n) => {
    if (n.tag === "img") assert.fail("markup was created");
    if (n.text?.includes("<img")) hostile++;
  });
  assert.ok(hostile >= 3);
});

// spec: S94-6
test("the overview route parses, links back and has a nav entry", () => {
  assert.deepEqual(parseHash("#/overview"), { view: "overview" });
  assert.equal(linkTo({ view: "overview" }), "#/overview");
  assert.deepEqual(parseHash(linkTo({ view: "overview" })), { view: "overview" });
  assert.equal(parseHash("#/overview/x").view, "notfound");
  assert.match(readFileSync("public/index.html", "utf8"), /<a href="#\/overview">Overview<\/a>/);
});

// spec: S94-7
test("figures and the as-of time sit in the live region the refresh replaces", () => {
  const v = overviewView(ok(stats()));
  const regions = findAll(v, (e) => e.attrs["data-live"] !== undefined);
  assert.equal(regions.length, 1);
  assert.match(textOf(regions[0]), /As of\s+2026-12-18 10:00:00 UTC/);
  assert.match(textOf(regions[0]), /Land rate/);
  assert.equal(findAll(v, (e) => e.tag === "h1").length, 1, "the heading stays outside, so focus survives a refresh");
});

// spec: S94-7
test("the component refreshes on stream signals and by polling", () => {
  const src = readFileSync("src/components.ts", "utf8");
  const cls = src.match(/class SfOverview[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.match(cls, /pollMs = OVERVIEW_POLL_MS/);
  assert.match(cls, /wants\(\): boolean \{\s*return true;/);
  assert.match(src, /customElements\.define\("sf-overview", SfOverview\)/);
});
