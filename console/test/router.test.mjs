import { test } from "node:test";
import assert from "node:assert/strict";
import { parseHash, linkTo, fleetSearch, routeFromForm, VIEW_TAGS } from "../dist/js/router.js";

// spec: S41-5
test("routes parse from hashes", () => {
  assert.deepEqual(parseHash(""), { view: "fleet", query: {} });
  assert.deepEqual(parseHash("#/"), { view: "fleet", query: {} });
  assert.deepEqual(parseHash("#/system"), { view: "system" });
  assert.deepEqual(parseHash("#/workorders/wo-1"), { view: "workorder", id: "wo-1" });
  assert.equal(parseHash("#/nope").view, "notfound");
  assert.equal(parseHash("#/workorders/%E0%A4%A").view, "notfound", "a bad escape is not a crash");
});

// spec: S41-5
test("link then parse is the identity, for special characters too", () => {
  const routes = [
    { view: "fleet", query: {} },
    { view: "fleet", query: { status: "running", class: "bugfix", repo: "acme/api", limit: "20", cursor: "a-b_c" } },
    { view: "fleet", query: { repo: "a b&c=d#e" } },
    { view: "workorder", id: "wo/1 ?#%" },
    { view: "system" },
  ];
  for (const r of routes) assert.deepEqual(parseHash(linkTo(r)), r);
});

// spec: S41-2
test("fleet query keeps only known, non-empty keys in a fixed order", () => {
  const r = parseHash("#/?limit=20&evil=1&status=running&class=&repo=acme/api");
  assert.deepEqual(r.query, { status: "running", limit: "20", repo: "acme/api" });
  assert.equal(fleetSearch(r.query), "status=running&repo=acme%2Fapi&limit=20");
});

// spec: S41-2
test("submitting the filter form drops the cursor and blanks", () => {
  const r = routeFromForm([["status", "running"], ["class", ""], ["repo", " acme/api "], ["cursor", "x"], ["other", "y"]]);
  assert.deepEqual(r, { view: "fleet", query: { status: "running", repo: "acme/api" } });
});

// spec: S41-5
test("every route view has a custom element tag", () => {
  for (const v of ["fleet", "workorder", "system", "notfound"]) assert.match(VIEW_TAGS[v], /^sf-[a-z]+$/);
});
