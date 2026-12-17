// Shared test helpers: a fake fetch and a fake DOM, so tests run on node:test alone.
export function fakeFetch(routes) {
  const calls = [];
  const fn = async (url, init) => {
    calls.push({ url, init });
    const r = routes[url];
    if (r === undefined) throw new Error(`unexpected request ${url}`);
    if (r instanceof Error) throw r;
    return {
      ok: r.status >= 200 && r.status < 300,
      status: r.status,
      json: async () => {
        if (r.notJson) throw new SyntaxError("not json");
        return r.body;
      },
    };
  };
  fn.calls = calls;
  return fn;
}

export class FakeNode {
  constructor(tag, text) {
    this.tag = tag;
    this.text = text;
    this.attrs = {};
    this.children = [];
  }
  setAttribute(n, v) {
    this.attrs[n] = v;
  }
  append(...c) {
    this.children.push(...c);
  }
}
export const fakeDoc = {
  createElement: (t) => new FakeNode(t),
  createTextNode: (s) => new FakeNode("#text", s),
};
export function walk(n, f) {
  f(n);
  n.children.forEach((c) => walk(c, f));
}

export const summary = (o = {}) => ({
  id: "wo-1",
  repo: "acme/api",
  work_class: "bugfix",
  autonomy_level: "A3",
  status: "running",
  updated_at: "2026-12-13T10:00:00Z",
  budget_max_usd: 5,
  temporal: { workflow_id: "wo-1", run_id: "r", status: "RUNNING", start_time: "2026-12-13T09:00:00Z" },
  ...o,
});

export const record = (o = {}) => ({
  work_order: {
    id: "wo-1",
    target: { repo: "acme/api", base_branch: "main" },
    work_class: "bugfix",
    autonomy_level: "A3",
    policy: { risk_ceiling: "low", budget: { max_usd: 5 } },
    provenance: { requested_by: "human", principal: "agent-x" },
    created_at: "2026-12-13T09:00:00Z",
  },
  status: "awaiting-human",
  run_id: "r1",
  updated_at: "2026-12-13T10:00:00Z",
  run: {
    status: "awaiting-human",
    reason: "risk above ceiling",
    spent_usd: 1.5,
    autofixes: 2,
    branch: "factory/wo-1",
    pr_number: 7,
    head_sha: "abc123",
    risk: "medium",
    approver: "",
    merge_sha: "",
  },
  ...o,
});
