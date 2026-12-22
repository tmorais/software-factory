// Views: pure functions from API data to a node tree (S41-1 .. S41-7, S41-11). No DOM access, no I/O, so they run
// under node:test. Every API value is passed as a string child, which toDom turns into a text node.
import { ApiError, killReason } from "./api.js";
import type { AgentData, ListPage, Rate, Stats, System, Timeline, WorkOrderRecord } from "./model.js";
import { fleetSearch, linkTo, type FleetQuery } from "./router.js";
import { diagnostic, h, type VElement, type VNode } from "./vnode.js";

export const STATUSES = [
  "accepted", "running", "awaiting-human", "landed", "halted", "failed", "rejected", "shadow-completed",
] as const;
export const CLASSES = [
  "feature", "bugfix", "dependency-upgrade", "cve-patch", "migration", "flaky-test", "refactor",
] as const;
export const LIMITS = ["20", "50", "100", "200"] as const;

const REPO_RE = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}\/[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$/;

/** Result of a load: data or the error to show. */
export type Loaded<T> = { ok: true; data: T } | { ok: false; error: ApiError };

export function fmtTime(iso: string): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso === "" ? "unknown" : iso;
  return new Date(t).toISOString().replace("T", " ").slice(0, 19) + " UTC";
}

// Spec 222. The read model has no provider per run, so this is shown for every run.
const LOCAL_PRICE_NOTE = "local model tokens are priced at a nominal rate, not money billed";

export function fmtUsd(n: number): string {
  return `$${n.toFixed(2)}`;
}

function time(iso: string): VElement {
  const t = Date.parse(iso);
  return h("time", Number.isNaN(t) ? {} : { datetime: new Date(t).toISOString() }, fmtTime(iso));
}

/** Status is always text; the class only adds colour and comes from a fixed list, never from the value. */
export function statusBadge(status: string): VElement {
  const known = (STATUSES as readonly string[]).includes(status);
  return h("span", { class: `badge ${known ? `status-${status}` : "status-unknown"}` }, status === "" ? "unknown" : status);
}

function heading(text: string): VElement {
  return h("h1", { id: "view-heading", tabindex: -1 }, text);
}

export function errorView(error: ApiError, what: string): VElement {
  const notFound = error.status === 404;
  return h(
    "section",
    { "aria-labelledby": "view-heading" },
    heading(notFound ? `${what} not found` : `Could not load ${what.toLowerCase()}`),
    h(
      "div",
      { role: "alert", class: "error" },
      h("p", {}, error.message),
      error.status > 0 ? h("p", { class: "muted" }, `HTTP ${error.status}`) : undefined,
      h("button", { type: "button", "data-action": "retry" }, "Retry"),
      " ",
      h("a", { href: linkTo({ view: "fleet", query: {} }) }, "Back to the fleet"),
    ),
  );
}

export function notFoundView(): VElement {
  return h(
    "section",
    { "aria-labelledby": "view-heading" },
    heading("Page not found"),
    h("p", {}, "This address is not part of the console."),
    h("p", {}, h("a", { href: linkTo({ view: "fleet", query: {} }) }, "Back to the fleet")),
  );
}

// ---- Fleet ---------------------------------------------------------------------------------------------------

function select(id: string, name: string, label: string, options: readonly string[], current: string, anyLabel?: string): VElement {
  return h(
    "div",
    { class: "field" },
    h("label", { for: id }, label),
    h(
      "select",
      { id, name },
      anyLabel === undefined ? undefined : h("option", { value: "", selected: current === "" }, anyLabel),
      ...options.map((o) => h("option", { value: o, selected: o === current }, o)),
    ),
  );
}

export function filterForm(query: FleetQuery): VElement {
  const status = query.status ?? "";
  const cls = query.class ?? "";
  // A value from the URL that is not in the list still has to be visible, or the form would lie about the filter.
  const withCurrent = (list: readonly string[], cur: string): readonly string[] =>
    cur === "" || list.includes(cur) ? list : [...list, cur];
  return h(
    "form",
    { class: "filters", "data-sf-filter": true, "aria-label": "Filter Work Orders" },
    select("f-status", "status", "Status", withCurrent(STATUSES, status), status, "Any status"),
    select("f-class", "class", "Work class", withCurrent(CLASSES, cls), cls, "Any class"),
    h(
      "div",
      { class: "field" },
      h("label", { for: "f-repo" }, "Repository (owner/name)"),
      h("input", { id: "f-repo", name: "repo", type: "text", value: query.repo ?? "", autocomplete: "off" }),
    ),
    select("f-limit", "limit", "Rows per page", withCurrent(LIMITS, query.limit ?? ""), query.limit ?? "", "Default (50)"),
    h("button", { type: "submit" }, "Apply filters"),
    " ",
    h("a", { href: linkTo({ view: "fleet", query: {} }) }, "Clear"),
  );
}

/**
 * The part of a view that a live refresh replaces (S92-2). Everything outside it, such as the heading and the filter
 * form with its unsubmitted text, is never touched by a background refresh.
 */
function liveRegion(...children: (VNode | undefined)[]): VElement {
  return h("div", { "data-live": true, tabindex: -1 }, ...children);
}

/** `changed` are the ids whose row differs from the previous snapshot; they get a text badge until the next sync. */
export function fleetView(query: FleetQuery, result: Loaded<ListPage>, changed: ReadonlySet<string> = new Set()): VElement {
  const form = filterForm(query);
  if (!result.ok) {
    const e = errorView(result.error, "Work Orders");
    // Keep the filters on screen so the user can fix a bad one (the API answers 400 for an unknown value).
    return h("section", { "aria-labelledby": "view-heading" }, ...e.children.slice(0, 1), form, liveRegion(...e.children.slice(1)));
  }
  const page = result.data;
  const body: VNode[] = [];
  if (page.temporal_visibility !== "ok") {
    body.push(h("p", { class: "muted", role: "status" }, `Run status is unavailable: ${page.temporal_visibility || "unknown reason"}.`));
  }
  if (page.items.length === 0) {
    body.push(
      h(
        "p",
        { role: "status", class: "empty" },
        fleetSearch(query) === "" ? "No Work Orders yet." : "No Work Orders match these filters.",
      ),
    );
  } else {
    body.push(
      h(
        "table",
        { class: "fleet" },
        h("caption", { tabindex: -1 }, "Work Orders, newest update first"),
        h(
          "thead",
          {},
          h(
            "tr",
            {},
            ...["ID", "Repository", "Class", "Autonomy", "Status", "Run", "Budget", "Updated"].map((c) => h("th", { scope: "col" }, c)),
          ),
        ),
        h(
          "tbody",
          {},
          ...page.items.map((s) =>
            h(
              "tr",
              {},
              h("th", { scope: "row" }, h("a", { href: linkTo({ view: "workorder", id: s.id }) }, s.id)),
              h("td", {}, s.repo),
              h("td", {}, s.work_class),
              h("td", {}, s.autonomy_level),
              h(
                "td",
                {},
                statusBadge(s.status),
                changed.has(s.id) ? " " : undefined,
                changed.has(s.id) ? h("span", { class: "badge updated" }, "updated") : undefined,
              ),
              h("td", {}, s.temporal ? s.temporal.status : "-"),
              h("td", {}, typeof s.budget_max_usd === "number" ? fmtUsd(s.budget_max_usd) : "-"),
              h("td", {}, time(s.updated_at)),
            ),
          ),
        ),
      ),
    );
  }
  const links: VNode[] = [];
  if (query.cursor !== undefined) {
    const { cursor: _drop, ...rest } = query;
    links.push(h("a", { href: linkTo({ view: "fleet", query: rest }) }, "Newest"));
  }
  if (page.next_cursor !== undefined) {
    if (links.length > 0) links.push(" ");
    links.push(h("a", { href: linkTo({ view: "fleet", query: { ...query, cursor: page.next_cursor } }), rel: "next" }, "Older"));
  }
  if (links.length > 0) body.push(h("nav", { "aria-label": "Pages" }, ...links));
  const region = liveRegion(...body);
  if (page.items.length > 0) {
    // A narrow viewport needs a keyboard stop for horizontal scrolling.
    region.attrs = { ...region.attrs, tabindex: 0, role: "region", "aria-label": "Work Order results" };
  }
  return h("section", { "aria-labelledby": "view-heading" }, heading("Work Orders"), form, region);
}

// ---- Work Order ----------------------------------------------------------------------------------------------

function facts(rows: [string, VNode | undefined][]): VElement {
  return h(
    "dl",
    { class: "facts" },
    ...rows.flatMap(([k, v]) => (v === undefined ? [] : [h("dt", {}, k), h("dd", {}, v)])),
  );
}

function opt(v: string | undefined): string | undefined {
  return v === undefined || v === "" ? undefined : v;
}

export function workOrderView(id: string, record: Loaded<WorkOrderRecord>, timeline: Loaded<Timeline>, agent?: Loaded<AgentData>): VElement {
  if (!record.ok) return errorView(record.error, "Work Order");
  const rec = record.data;
  const wo = rec.work_order;
  const run = rec.run;
  const repo = wo.target.repo;
  const pr =
    run?.pr_number !== undefined && run.pr_number > 0 && REPO_RE.test(repo)
      ? h("a", { href: `https://github.com/${repo}/pull/${run.pr_number}`, rel: "noopener noreferrer" }, `${repo}#${run.pr_number}`)
      : run?.pr_number !== undefined && run.pr_number > 0
        ? `#${run.pr_number}`
        : undefined;
  const spent = run ? `${fmtUsd(run.spent_usd)} of ${fmtUsd(wo.policy.budget.max_usd)} (${LOCAL_PRICE_NOTE})` : `budget ${fmtUsd(wo.policy.budget.max_usd)}`;
  return h(
    "section",
    { "aria-labelledby": "view-heading" },
    heading(wo.id || id),
    liveRegion(
      h("p", {}, a11yStatus(rec.status)),
      h(
        "section",
        { "aria-labelledby": "h-run" },
        h("h2", { id: "h-run" }, "Run"),
        facts([
          ["Reason", opt(run?.reason)],
          ["Live status", run?.status],
          ["Spend", spent],
          ["Budget used", run && wo.policy.budget.max_usd > 0
            ? Math.min(100, Math.floor(run.spent_usd / wo.policy.budget.max_usd * 100)) + "%" : undefined],
          ["Workflow", diagnosticLink("Temporal workflow history", rec.temporal_url)],
          ["Traces", diagnosticLink("Jaeger agent traces", rec.jaeger_url)],
          ["Auto-fixes", run ? String(run.autofixes) : undefined],
          ["Risk", opt(run?.risk)],
          ["Decision", run?.decision ? (run.decision.approve ? "Approved" : "Rejected") : undefined],
          ["Decided by", opt(run?.decision?.by ?? run?.approver)],
          ["Decision SHA", opt(run?.decision?.head_sha)],
          ["Proof SHA256", opt(run?.decision?.proof_ref)],
          ["Branch", opt(run?.branch)],
          ["Pull request", pr],
          ["Head SHA", opt(run?.head_sha)],
          ["Merge SHA", opt(run?.merge_sha)],
          ["Run ID", opt(rec.run_id)],
          ["Updated", time(rec.updated_at)],
        ]),
        run === undefined ? h("p", { class: "muted" }, "Live run state is not available.") : undefined,
      ),
      h(
        "section",
        { "aria-labelledby": "h-wo" },
        h("h2", { id: "h-wo" }, "Work Order"),
        facts([
          ["Budget tier", wo.policy.budget.tier],
          ["Forbidden paths", String(wo.policy.forbidden_paths?.length ?? 0)],
          ["Verification", wo.plan?.verification_command ? "Configured" : "Unknown"],
          ["Tenant", wo.tenant ? [wo.tenant.org, wo.tenant.team, wo.tenant.project].join(" / ") : undefined],
          ["Repository", `${repo} (base ${wo.target.base_branch})`],
          ["Work class", wo.work_class],
          ["Autonomy", wo.autonomy_level],
          ["Risk ceiling", wo.policy.risk_ceiling],
          ["Requested by", `${wo.provenance.requested_by} (principal ${wo.provenance.principal})`],
          ["Intent", opt(wo.intent_ref)],
          ["Created", time(wo.created_at)],
        ]),
      ),
      queueSection(rec.queue),
      agent && agentSection(agent),
      timelineSection(timeline),
    ),
  );
}

function queueSection(queue: WorkOrderRecord["queue"]): VElement | undefined {
  if (!queue || (queue.state !== "waiting" && queue.state !== "landing")) return;
  const ms = (n?: number) => n === undefined ? undefined : `${n} ms`;
  return h("section", {}, h("h2", {}, "Landing queue"), facts([
    ["State", queue.state],
    ["Position", queue.position ? String(queue.position) : undefined],
    ["Wait", ms(queue.wait_ms ?? queue.slot_wait_ms)],
    ["Slot held", ms(queue.held_ms)],
  ]));
}

function agentSection(agent: Loaded<AgentData>): VElement {
  const data = agent.ok ? agent.data : undefined;
  const calls = data?.invocations ?? [];
  const message = data?.disabled ? "Tracing disabled."
    : !data || data.degraded ? (calls.length ? "Partial telemetry." : "Telemetry unavailable.")
    : !calls.length ? "No agent invocations recorded." : undefined;
  return h("section", {}, h("h2", {}, "Agent telemetry"),
    message && h("p", {}, message),
    data?.truncated && h("p", {}, "Results truncated."),
    calls.length > 0 && h("ol", {}, ...calls.map((call) => h("li", {}, facts([
      ["Model", call.model],
      ["Input tokens", String(call.input ?? "unknown")],
      ["Output tokens", String(call.output ?? "unknown")],
      ["Tool calls", String(call.count ?? "unknown")],
      ["Tools", call.tools.join(", ") || undefined],
      ["Trace", call.trace ? h("a", { href: call.trace, rel: "noopener noreferrer" }, "Open in Jaeger") : undefined],
    ])))),
  );
}

function a11yStatus(status: string): VNode {
  return h("span", {}, "Status: ", statusBadge(status));
}

export function timelineSection(timeline: Loaded<Timeline>): VElement {
  const head = h("h2", { id: "h-timeline" }, "Timeline");
  if (!timeline.ok) {
    return h(
      "section",
      { "aria-labelledby": "h-timeline" },
      head,
      h("p", { role: "alert", class: "error" }, `Timeline unavailable: ${timeline.error.message}`),
    );
  }
  const t = timeline.data;
  if (t.events.length === 0) {
    return h(
      "section",
      { "aria-labelledby": "h-timeline" },
      head,
      h(
        "p",
        { role: "status", class: "empty" },
        t.source === "audit" ? "No audit events recorded yet." : `No timeline: audit read path is ${t.source || "unavailable"}.`,
      ),
    );
  }
  return h(
    "section",
    { "aria-labelledby": "h-timeline" },
    head,
    h(
      "ol",
      { class: "timeline" },
      ...t.events.map((e) =>
        h(
          "li",
          {},
          h("div", {}, time(e.at), " ", h("strong", {}, e.type), e.sha ? ` ${e.sha.slice(0, 12)}` : undefined),
          e.attrs && Object.keys(e.attrs).length > 0
            ? h(
                "dl",
                { class: "attrs" },
                ...Object.keys(e.attrs)
                  .sort()
                  .flatMap((k) => [h("dt", {}, k), h("dd", {}, e.attrs?.[k] ?? "")]),
              )
            : undefined,
        ),
      ),
    ),
  );
}

// ---- System --------------------------------------------------------------------------------------------------

function diagnosticLink(label: string, href: unknown): VNode | undefined {
  return diagnostic(href) ? h("a", { href, rel: "noopener noreferrer" }, label) : undefined;
}

/**
 * State and detail cells for one kill flag. Only an explicit `killed: false` with no `error` key is active
 * (invariant 3, specs 218 and 223). `stale` means the last refresh failed, so no earlier value still counts.
 */
function killCells(k: { killed?: unknown; error?: unknown; reason?: string } | undefined, stale: boolean): VElement[] {
  const unknown = stale ? "could not be refreshed"
    : k === undefined ? "not reported"
    : "error" in k || typeof k.killed !== "boolean" ? killReason(k.error)
    : undefined;
  const active = unknown === undefined && k?.killed === false;
  return [
    h("td", {}, h("span", { class: `badge ${active ? "status-landed" : "status-halted"}` }, active ? "active" : "killed")),
    h("td", {}, unknown === undefined ? (k?.reason ?? "") : `State unknown: ${unknown}`),
  ];
}

function selfHostingTable(k: System["self_hosting_kill"], stale: boolean): VElement {
  return h(
    "table",
    {},
    h("caption", {}, "Self-hosting kill switch (Work Orders targeting the factory's own repository)"),
    h("thead", {}, h("tr", {}, ...["Target", "State", "Detail"].map((c) => h("th", { scope: "col" }, c)))),
    h(
      "tbody",
      {},
      h("tr", {}, h("th", { scope: "row" }, "Self-hosting"), ...killCells(k, stale)),
    ),
  );
}

/** `stale`: the refresh after this data failed. Kill state then reads unknown and a notice says why. */
export function systemView(result: Loaded<System>, stale = false): VElement {
  if (!result.ok) return errorView(result.error, "System");
  const sys = result.data;
  return h(
    "section",
    { "aria-labelledby": "view-heading" },
    heading("System"),
    liveRegion(
      stale
        ? h("p", { role: "alert", class: "notice" }, "Could not refresh. This page may be out of date.")
        : undefined,
      sys.checked_at ? h("p", {}, "Checked ", time(sys.checked_at)) : undefined,
      diagnosticLink("Temporal UI", sys.temporal_ui),
      h(
        "section",
        { "aria-labelledby": "h-kill" },
        h("h2", { id: "h-kill" }, "Kill switch"),
        sys.kill_switch.length === 0
          ? h("p", { class: "empty" }, "No kill-switch state reported.")
          : h(
              "table",
              {},
              h("caption", {}, "Kill-switch state per work class"),
              h("thead", {}, h("tr", {}, ...["Work class", "State", "Detail"].map((c) => h("th", { scope: "col" }, c)))),
              h(
                "tbody",
                {},
                ...sys.kill_switch.map((k) =>
                  h("tr", {}, h("th", { scope: "row" }, k.work_class || "unknown class"), ...killCells(k, stale)),
                ),
              ),
            ),
        selfHostingTable(sys.self_hosting_kill, stale),
      ),
      h(
        "section",
        { "aria-labelledby": "h-health" },
        h("h2", { id: "h-health" }, "Health"),
        sys.components.length === 0
          ? h("p", { class: "empty" }, "No component health reported.")
          : h(
              "table",
              {},
              h("caption", {}, "Component health"),
              h("thead", {}, h("tr", {}, ...["Component", "State", "Detail"].map((c) => h("th", { scope: "col" }, c)))),
              h(
                "tbody",
                {},
                ...sys.components.map((c) =>
                  h(
                    "tr",
                    {},
                    h("th", { scope: "row" }, c.name),
                    h("td", {}, h("span", { class: `badge ${c.ok ? "status-landed" : "status-failed"}` }, c.ok ? "OK" : "failing")),
                    h("td", {}, c.detail ?? ""),
                  ),
                ),
              ),
            ),
      ),
    ),
  );
}

// ---- Overview ------------------------------------------------------------------------------------------------

/** Seconds in the two largest useful units: 45s, 12m 5s, 2h 3m, 1d 2h. */
export function fmtDuration(seconds: number): string {
  const s = Math.round(seconds);
  const d = Math.floor(s / 86400);
  const hh = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${hh}h`;
  if (hh > 0) return `${hh}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

function fmtPercent(v: number): string {
  return `${String(Math.round(v * 1000) / 10)}%`;
}

function plural(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** One figure: a label, its value (or "Unavailable" with the server's reason, never a zero), and what it covers. */
function figure(label: string, value: string | undefined, reason: string, basis: string, ...notes: string[]): VElement {
  return h(
    "div",
    { class: "figure" },
    h("dt", {}, label),
    h(
      "dd",
      {},
      value === undefined
        ? h("p", { class: "value unavailable" }, reason === "" ? "Unavailable" : `Unavailable: ${reason}`)
        : h("p", { class: "value" }, value),
      h("p", { class: "muted" }, basis),
      ...notes.map((n) => h("p", { class: "muted" }, n)),
    ),
  );
}

function rateFigure(label: string, r: Rate, noun: string): VElement {
  return figure(
    label,
    r.value === null ? undefined : fmtPercent(r.value),
    r.reason,
    `Sample: ${plural(r.sample, `${noun}`, `${noun}s`)}`,
  );
}

function countsTable(caption: string, first: string, rows: [string, number][], total: number): VElement {
  return h(
    "table",
    {},
    h("caption", {}, caption),
    h("thead", {}, h("tr", {}, h("th", { scope: "col" }, first), h("th", { scope: "col" }, "Work Orders"))),
    h(
      "tbody",
      {},
      ...rows.map(([name, n]) => h("tr", {}, h("th", { scope: "row" }, name), h("td", {}, String(n)))),
    ),
    h("tfoot", {}, h("tr", {}, h("th", { scope: "row" }, "Total"), h("td", {}, String(total)))),
  );
}

export function overviewView(result: Loaded<Stats>): VElement {
  if (!result.ok) return errorView(result.error, "Overview");
  const st = result.data;
  const statusRows: [string, number][] = [
    ...STATUSES.map((s): [string, number] => [s, st.by_status[s] ?? 0]),
    ...Object.entries(st.by_status).filter(([k]) => !(STATUSES as readonly string[]).includes(k)),
  ];
  const classRows = Object.entries(st.by_work_class).sort(([a], [b]) => a.localeCompare(b));
  const d = st.duration;
  return h(
    "section",
    { "aria-labelledby": "view-heading" },
    heading("Overview"),
    liveRegion(
      h(
        "p",
        { class: "muted" },
        "Counts cover Work Orders last updated in the past 24 hours. As of ",
        time(st.until),
        ".",
      ),
      st.truncated
        ? h(
            "p",
            { role: "status", class: "notice" },
            "Truncated: the window holds more Work Orders than the server scans, so every figure covers only the newest ones.",
          )
        : undefined,
      h(
        "section",
        { "aria-labelledby": "h-outcomes" },
        h("h2", { id: "h-outcomes" }, "Outcomes"),
        h(
          "dl",
          { class: "figures" },
          figure("Updated in window", String(st.total), "", "Work Orders last updated in the past 24 hours"),
          figure("Terminal", String(st.terminal), "", "Landed, halted, failed, rejected or shadow-completed"),
          rateFigure("Land rate", st.land_rate, "terminal Work Order"),
          rateFigure("Auto-Fix incidence", st.auto_fix_rate, "sampled terminal Work Order"),
          figure(
            "Duration p50",
            d.p50 === null ? undefined : fmtDuration(d.p50),
            d.reason,
            `Sample: ${plural(d.sample, "terminal Work Order", "terminal Work Orders")}`,
            "Creation to last status update",
          ),
          figure(
            "Duration p90",
            d.p90 === null ? undefined : fmtDuration(d.p90),
            d.reason,
            `Sample: ${plural(d.sample, "terminal Work Order", "terminal Work Orders")}`,
          ),
          figure(
            "Agent spend (sampled)",
            st.spend.agent_usd === null ? undefined : fmtUsd(st.spend.agent_usd),
            st.spend.reason,
            `Sample: ${plural(st.spend.sample, "terminal Work Order", "terminal Work Orders")}`,
            `Lower bound, not total cost: agent step only. Excludes Auto-Fix attempts, which record no cost, and Work Orders outside the sample. Note: ${LOCAL_PRICE_NOTE}.`,
          ),
        ),
      ),
      h(
        "section",
        { "aria-labelledby": "h-counts" },
        h("h2", { id: "h-counts" }, "Counts"),
        st.total === 0
          ? h("p", { role: "status", class: "empty" }, "No Work Orders were updated in this window.")
          : h(
              "div",
              { class: "tables" },
              countsTable("Current status", "Status", statusRows, st.total),
              countsTable("Work class", "Work class", classRows, st.total),
            ),
      ),
    ),
  );
}
