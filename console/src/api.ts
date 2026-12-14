// API client for the /v1 read model (S41-1, S41-6). Same-origin only: Caddy proxies /v1 to factoryd (ADR-0023).
import { fleetSearch, type FleetQuery } from "./router.js";
import type { ListPage, System, Timeline, WorkOrderRecord } from "./model.js";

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
  init?: { headers?: Record<string, string> },
) => Promise<{ ok: boolean; status: number; json(): Promise<unknown> }>;

export interface Api {
  listWorkOrders(query: FleetQuery): Promise<ListPage>;
  getWorkOrder(id: string): Promise<WorkOrderRecord>;
  getTimeline(id: string): Promise<Timeline>;
  getSystem(): Promise<System>;
}

export function createApi(fetchFn: FetchLike): Api {
  async function get(path: string): Promise<unknown> {
    if (!path.startsWith("/v1/")) throw new ApiError(0, "Refusing a request outside /v1");
    let res;
    try {
      res = await fetchFn(path, { headers: { Accept: "application/json" } });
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
    async getSystem() {
      const body = await get("/v1/system");
      if (!isObject(body)) throw shape("system");
      const arr = (v: unknown): Record<string, unknown>[] => (Array.isArray(v) ? v.filter(isObject) : []);
      return {
        kill_switch: arr(body["kill_switch"]).map((k) => {
          const ks: System["kill_switch"][number] = { work_class: str(k["work_class"]), killed: k["killed"] === true };
          if (typeof k["reason"] === "string" && k["reason"] !== "") ks.reason = k["reason"];
          if (typeof k["error"] === "string" && k["error"] !== "") ks.error = k["error"];
          return ks;
        }),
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

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function str(v: unknown): string {
  return typeof v === "string" ? v : v === undefined || v === null ? "" : String(v);
}

function shape(what: string): ApiError {
  return new ApiError(0, `The factory API sent an unexpected ${what} response`);
}
