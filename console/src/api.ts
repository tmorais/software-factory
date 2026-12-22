// API client for the /v1 read model (S41-1, S41-6). Same-origin only: Caddy proxies /v1 to factoryd (ADR-0023).
import { safeTrace } from "./vnode.js";
import { fleetSearch, type FleetQuery } from "./router.js";
import type { AgentData, KillFlag, ListPage, Rate, Stats, System, Timeline, WorkOrderRecord } from "./model.js";

/** status 0 means the server could not be reached or sent something that is not the read model. */
export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

export type FetchLike = (
  input: string,
  init?: { signal?: AbortSignal; headers?: Record<string, string> },
) => Promise<{ ok: boolean; status: number; json(): Promise<unknown> }>;

export interface Api {
  listWorkOrders(query: FleetQuery): Promise<ListPage>;
  getWorkOrder(id: string): Promise<WorkOrderRecord>;
  getAgent(id: string): Promise<AgentData>;
  getTimeline(id: string): Promise<Timeline>;
  getSystem(): Promise<System>;
  getStats(): Promise<Stats>;
}

export function createApi(fetchFn: FetchLike): Api {
  async function get(path: string, signal?: AbortSignal): Promise<unknown> {
    if (!path.startsWith("/v1/")) throw new ApiError(0, "Refusing a request outside /v1");
    let res;
    try {
      res = await fetchFn(path, { ...(signal && { signal }), headers: { Accept: "application/json" } });
    } catch {
      throw new ApiError(0, "Cannot reach the factory API");
    }
    let body: unknown;
    try {
      body = await res.json();
    } catch {
      if (!res.ok) throw new ApiError(res.status, `Request failed (HTTP ${res.status})`);
      throw new ApiError(0, "The factory API sent a response that is not JSON");
    }
    if (!res.ok) {
      const msg =
        isObject(body) && typeof body["error"] === "string" ? body["error"] : `Request failed (HTTP ${res.status})`;
      throw new ApiError(res.status, msg);
    }
    return body;
  }

  return {
    async listWorkOrders(query) {
      const s = fleetSearch(query);
      const body = await get(s === "" ? "/v1/workorders" : `/v1/workorders?${s}`);
      if (!isObject(body) || !Array.isArray(body["items"])) throw shape("work order list");
      const page: ListPage = {
        items: body["items"].filter(isObject).map(toSummary),
        temporal_visibility: str(body["temporal_visibility"]),
      };
      if (typeof body["next_cursor"] === "string" && body["next_cursor"] !== "") page.next_cursor = body["next_cursor"];
      return page;
    },
    async getWorkOrder(id) {
      const body = await get(`/v1/workorders/${encodeURIComponent(id)}`);
      if (!isObject(body) || !isObject(body["work_order"])) throw shape("work order");
      return body as unknown as WorkOrderRecord;
    },
    async getAgent(id) {
      const body = await get(`/v1/runs/${encodeURIComponent(id)}/agent`, AbortSignal.timeout(5000));
      if (!isObject(body) || body.work_order_id !== id || !Array.isArray(body.invocations)) throw shape("agent");
      const count = (value: unknown) => typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : null;
      const tool = (name: unknown): name is string =>
        typeof name === "string" && (name === "[redacted]" || /^[A-Za-z0-9_.:-]{1,64}$/.test(name));
      return {
        disabled: body.reason === "jaeger not configured",
        degraded: body.status !== "ok",
        truncated: body.truncated === true,
        invocations: body.invocations.filter(isObject).map((inv) => ({
          model: typeof inv.model === "string" && /^[A-Za-z0-9_.:/@-]{1,100}$/.test(inv.model)
            ? inv.model : inv.model ? "[redacted]" : "unknown",
          input: count(inv.input_tokens),
          output: count(inv.output_tokens),
          count: count(inv.tool_call_count),
          tools: Array.isArray(inv.tool_calls) ? inv.tool_calls.filter(tool) : [],
          trace: safeTrace(inv.trace_url) && inv.trace_url.split("/").at(-1) === inv.trace_id ? inv.trace_url : "",
        })),
      };
    },
    async getTimeline(id) {
      const body = await get(`/v1/workorders/${encodeURIComponent(id)}/timeline`);
      if (!isObject(body) || !Array.isArray(body["events"])) throw shape("timeline");
      return {
        work_order_id: str(body["work_order_id"]),
        source: str(body["source"]),
        events: body["events"].filter(isObject).map((e) => {
          const ev: Timeline["events"][number] = { type: str(e["type"]), at: str(e["at"]) };
          if (typeof e["sha"] === "string" && e["sha"] !== "") ev.sha = e["sha"];
          if (isObject(e["attrs"])) {
            ev.attrs = Object.fromEntries(Object.entries(e["attrs"]).map(([k, v]) => [k, str(v)]));
          }
          return ev;
        }),
      };
    },
    async getStats() {
      const body = await get("/v1/stats?window=24h");
      if (!isObject(body) || !isCount(body["total"])) throw shape("stats");
      const rate = (v: unknown): Rate => {
        const o = isObject(v) ? v : {};
        return { value: ratio(o["value"]), sample: count(o["sample"]), reason: str(o["reason"]) };
      };
      const dur = isObject(body["duration_seconds"]) ? body["duration_seconds"] : {};
      const spend = isObject(body["spend"]) ? body["spend"] : {};
      return {
        window: str(body["window"]),
        since: str(body["since"]),
        until: str(body["until"]),
        total: body["total"],
        truncated: body["truncated"] === true,
        by_status: counts(body["by_status"]),
        by_work_class: counts(body["by_work_class"]),
        terminal: count(body["terminal"]),
        land_rate: rate(body["land_rate"]),
        auto_fix_rate: rate(body["auto_fix_rate"]),
        duration: {
          p50: seconds(dur["p50"]),
          p90: seconds(dur["p90"]),
          sample: count(dur["sample"]),
          reason: str(dur["reason"]),
        },
        spend: { agent_usd: seconds(spend["agent_usd"]), sample: count(spend["sample"]), reason: str(spend["reason"]) },
      };
    },
    async getSystem() {
      // Under the 5 s polling fallback, so a hung API fails the refresh before the next one replaces it (spec 223).
      const body = await get("/v1/system", AbortSignal.timeout(4500));
      if (!isObject(body)) throw shape("system");
      const arr = (v: unknown): Record<string, unknown>[] => (Array.isArray(v) ? v.filter(isObject) : []);
      return {
        checked_at: str(body["checked_at"]),
        temporal_ui: str(body["temporal_ui"]),
        // Not through arr(): a malformed row stays on screen as unknown instead of being dropped.
        kill_switch: (Array.isArray(body["kill_switch"]) ? body["kill_switch"] : []).map((v: unknown) => {
          const k = isObject(v) ? v : {};
          const ks: System["kill_switch"][number] = { work_class: str(k["work_class"]), ...killFlag(v) };
          if (typeof k["reason"] === "string" && k["reason"] !== "") ks.reason = k["reason"];
          return ks;
        }),
        self_hosting_kill: killFlag(body["self_hosting_kill"]),
        components: arr(body["components"]).map((c) => {
          const comp: System["components"][number] = { name: str(c["name"]), ok: c["ok"] === true };
          if (typeof c["detail"] === "string" && c["detail"] !== "") comp.detail = c["detail"];
          return comp;
        }),
      };
    },
  };
}

function toSummary(o: Record<string, unknown>): ListPage["items"][number] {
  const s: ListPage["items"][number] = {
    id: str(o["id"]),
    repo: str(o["repo"]),
    work_class: str(o["work_class"]),
    autonomy_level: str(o["autonomy_level"]),
    status: str(o["status"]),
    updated_at: str(o["updated_at"]),
    budget_max_usd: typeof o["budget_max_usd"] === "number" ? o["budget_max_usd"] : 0,
  };
  if (typeof o["run_id"] === "string" && o["run_id"] !== "") s.run_id = o["run_id"];
  const t = o["temporal"];
  if (isObject(t)) {
    s.temporal = {
      workflow_id: str(t["workflow_id"]),
      run_id: str(t["run_id"]),
      status: str(t["status"]),
      start_time: str(t["start_time"]),
    };
  }
  return s;
}

/** Fails closed (invariant 3): only a boolean `killed` with no `error` key is taken at its word. */
function killFlag(v: unknown): KillFlag {
  if (isObject(v) && typeof v["killed"] === "boolean" && !("error" in v)) return { killed: v["killed"] };
  return { killed: true, error: killReason(isObject(v) ? v["error"] : undefined) };
}

/** The text shown for an unknown kill state: the reported error, when it is readable text. */
export function killReason(error: unknown): string {
  return typeof error === "string" && error !== "" ? error : "missing or malformed value";
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function str(v: unknown): string {
  return typeof v === "string" ? v : v === undefined || v === null ? "" : String(v);
}

function isCount(v: unknown): v is number {
  return typeof v === "number" && Number.isInteger(v) && v >= 0;
}

function count(v: unknown): number {
  return isCount(v) ? v : 0;
}

/** Only a finite number >= 0 is a measurement; anything else (null, missing, text) stays unknown. */
function seconds(v: unknown): number | null {
  return typeof v === "number" && Number.isFinite(v) && v >= 0 ? v : null;
}

function ratio(v: unknown): number | null {
  const n = seconds(v);
  return n !== null && n <= 1 ? n : null;
}

function counts(v: unknown): Record<string, number> {
  const out: Record<string, number> = {};
  if (isObject(v)) for (const [k, n] of Object.entries(v)) if (isCount(n)) out[k] = n;
  return out;
}

function shape(what: string): ApiError {
  return new ApiError(0, `The factory API sent an unexpected ${what} response`);
}
