import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { fleetView, workOrderView, systemView } from "../dist/js/views.js";
import { toDom, h, attrAllowed } from "../dist/js/vnode.js";
import { fakeDoc, walk, summary, record } from "./helpers.mjs";

const XSS = "<img src=x onerror=alert(1)>";
const ok = (data) => ({ ok: true, data });
const emptyTl = { work_order_id: "x", source: "audit", events: [] };

// spec: S41-7
test("hostile API values become text nodes, never elements", () => {
  const hostile = summary({ id: XSS, repo: XSS, work_class: XSS, status: XSS, autonomy_level: XSS });
  const rec = record();
  rec.work_order.id = XSS;
  rec.work_order.target.repo = XSS;
  rec.run.reason = XSS;
  rec.run.branch = XSS;
  rec.run.pr_number = 9;
  const tl = { work_order_id: XSS, source: "audit", events: [{ type: XSS, at: XSS, sha: XSS, attrs: { [XSS]: XSS } }] };
  const sys = { kill_switch: [{ work_class: XSS, killed: true, reason: XSS }], components: [{ name: XSS, ok: false, detail: XSS }] };
  const trees = [
    fleetView({ repo: XSS }, ok({ items: [hostile], next_cursor: XSS, temporal_visibility: XSS })),
    workOrderView(XSS, ok(rec), ok(tl)),
    systemView(ok(sys)),
  ];
  for (const tree of trees) {
    let hostileText = 0;
    walk(toDom(fakeDoc, tree), (n) => {
      assert.ok(!["img", "script", "iframe", "style"].includes(n.tag), `unexpected <${n.tag}>`);
      for (const [k, v] of Object.entries(n.attrs)) {
        assert.ok(!k.startsWith("on"), `attribute ${k}`);
        if (k === "href") assert.match(v, /^#\//, "a hostile repo must not become an external link");
      }
      if (n.tag === "#text" && n.text.includes("<img")) hostileText++;
    });
    assert.ok(hostileText > 0, "the hostile string is present, as text");
  }
});

// spec: S41-7
test("a hostile repo never becomes a GitHub link, a good one does", () => {
  const bad = record();
  bad.work_order.target.repo = "acme/api/../../evil";
  const hrefs = [];
  walk(toDom(fakeDoc, workOrderView("wo-1", ok(bad), ok(emptyTl))), (n) => {
    if (n.attrs.href) hrefs.push(n.attrs.href);
  });
  assert.deepEqual(hrefs.filter((x) => x.startsWith("https:")), []);
  const good = [];
  walk(toDom(fakeDoc, workOrderView("wo-1", ok(record()), ok(emptyTl))), (n) => {
    if (n.attrs.href) good.push(n.attrs.href);
  });
  assert.ok(good.includes("https://github.com/acme/api/pull/7"));
});

// spec: S41-7
test("the node builder refuses dangerous tags and attributes", () => {
  assert.throws(() => h("script"), /not allowed/);
  assert.throws(() => h("iframe"), /not allowed/);
  assert.equal(attrAllowed("onclick", "x"), false);
  assert.equal(attrAllowed("style", "x"), false);
  assert.equal(attrAllowed("src", "x"), false);
  assert.equal(attrAllowed("href", "javascript:alert(1)"), false);
  assert.equal(attrAllowed("href", "https://evil.example/"), false);
  assert.equal(attrAllowed("href", "#/system"), true);
  const dom = toDom(fakeDoc, h("a", { href: "javascript:alert(1)", onclick: "x()", class: "ok" }, "t"));
  assert.deepEqual(dom.attrs, { class: "ok" });
});

const sources = () => readdirSync("src").filter((f) => f.endsWith(".ts")).map((f) => [f, readFileSync(`src/${f}`, "utf8").replace(/\/\/.*$/gm, "")]);

// spec: S41-7
test("no source file uses an HTML sink or dynamic code", () => {
  const sinks = /innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\s*\(|new Function|DOMParser|createContextualFragment/;
  for (const [f, code] of sources()) assert.doesNotMatch(code, sinks, f);
});

// spec: S41-8
test("no source file names another origin or opens another channel", () => {
  for (const [f, code] of sources()) {
    const urls = [...code.matchAll(/https?:\/\/[^\s"'`)]+/g)].map((m) => m[0]);
    assert.deepEqual(urls.filter((u) => !u.startsWith("https://github.com/${")), [], f);
    assert.doesNotMatch(code, /XMLHttpRequest|WebSocket|sendBeacon|importScripts/, f);
    // spec: S92-9 - the one allowed channel is the same-origin event stream, opened from components.ts only.
    const streams = code.match(/new EventSource\(/g) ?? [];
    assert.equal(streams.length, f === "components.ts" ? 1 : 0, f);
  }
});

// spec: S41-8
test("index.html loads only same-origin assets and has no inline script or style", () => {
  const html = readFileSync("public/index.html", "utf8");
  assert.doesNotMatch(html, /<script(?![^>]*\ssrc=)/);
  assert.doesNotMatch(html, /<style|\sstyle=|\son[a-z]+=/);
  for (const m of html.matchAll(/(?:src|href)="([^"]+)"/g)) assert.match(m[1], /^(\/|#)/, m[1]);
});
