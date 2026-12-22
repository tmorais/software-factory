// The self-hosting kill state in the System view. Spec: docs/specs/218-console-self-hosting-kill.md
import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../dist/js/api.js";
import { systemView } from "../dist/js/views.js";
import { findAll, textOf, toDom } from "../dist/js/vnode.js";
import { fakeDoc, fakeFetch, walk } from "./helpers.mjs";

const decode = async (extra) =>
  createApi(fakeFetch({ "/v1/system": { status: 200, body: { kill_switch: [], components: [], ...extra } } })).getSystem();

// No class rows, so every badge in the view belongs to the self-hosting row.
const render = (sys) => {
  const view = systemView({ ok: true, data: sys });
  const badges = findAll(view, (e) => String(e.attrs.class).startsWith("badge"));
  assert.equal(badges.length, 1);
  return { view, text: textOf(view), state: textOf(badges[0]), cls: badges[0].attrs.class };
};

function assertState(sys, state, unknown) {
  const r = render(sys);
  assert.equal(r.state, state);
  assert.equal(r.cls, state === "active" ? "badge status-landed" : "badge status-halted");
  assert.equal(r.text.includes("State unknown"), unknown, r.text);
  assert.equal(/\bactive\b/.test(r.text), state === "active", r.text);
  return r;
}

// spec: S218-1
test("an explicit killed:false is active, even with no class rows", async () => {
  const r = assertState(await decode({ self_hosting_kill: { killed: false } }), "active", false);
  assert.match(r.text, /No kill-switch state reported/);
  assert.equal(findAll(r.view, (e) => e.tag === "caption" && textOf(e).startsWith("Self-hosting")).length, 1);
  assert.equal(findAll(r.view, (e) => e.tag === "th" && e.attrs.scope === "row").length, 1);
});

// spec: S218-2
test("killed:true is killed and not unknown", async () => {
  assertState(await decode({ self_hosting_kill: { killed: true } }), "killed", false);
});

// spec: S218-3
test("a present error is never active", async () => {
  for (const error of ["flag unreadable", "", 0, false, null, { message: "x" }]) {
    for (const killed of [false, true]) {
      assertState(await decode({ self_hosting_kill: { killed, error } }), "killed", true);
    }
    assertState({ kill_switch: [], components: [], self_hosting_kill: { killed: false, error } }, "killed", true);
  }
  assert.match(render(await decode({ self_hosting_kill: { killed: true, error: "flag unreadable" } })).text, /State unknown: flag unreadable/);
});

// spec: S218-4
test("a missing field is killed and unknown", async () => {
  assertState(await decode({}), "killed", true);
  assertState({ kill_switch: [], components: [] }, "killed", true);
});

// spec: S218-5
test("a malformed value is killed and unknown", async () => {
  const bad = [null, false, "active", [], [{ killed: false }], {}, { killed: "false" }, { killed: 0 }, { killed: null }];
  for (const self_hosting_kill of bad) {
    assertState(await decode({ self_hosting_kill }), "killed", true);
  }
});

// spec: S218-6
test("an HTML payload in the error renders inert", async () => {
  const XSS = '<img src=x onerror="alert(1)">';
  const sys = await decode({ self_hosting_kill: { killed: false, error: XSS } });
  let asText = 0;
  walk(toDom(fakeDoc, systemView({ ok: true, data: sys })), (n) => {
    assert.notEqual(n.tag, "img");
    assert.ok(Object.keys(n.attrs).every((k) => !k.startsWith("on")));
    if (n.tag === "#text" && n.text.includes(XSS)) asText++;
  });
  assert.equal(asText, 1);
});
