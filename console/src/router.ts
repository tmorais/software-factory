// Hash router (S41-5). The route lives in location.hash, so a reload or a shared link restores the view and the
// static server needs no rewrite rules.

export const FLEET_KEYS = ["status", "class", "repo", "limit", "cursor"] as const;
export type FleetKey = (typeof FLEET_KEYS)[number];
export type FleetQuery = Partial<Record<FleetKey, string>>;

export type Route =
  | { view: "fleet"; query: FleetQuery }
  | { view: "workorder"; id: string }
  | { view: "overview" }
  | { view: "system" }
  | { view: "notfound"; hash: string };

/** Route table: one custom element per view. Later features (stats, runs, queue) add a row here. */
export const VIEW_TAGS: Record<Route["view"], string> = {
  fleet: "sf-fleet",
  workorder: "sf-workorder",
  overview: "sf-overview",
  system: "sf-system",
  notfound: "sf-notfound",
};

export function parseHash(hash: string): Route {
  const raw = hash.startsWith("#") ? hash.slice(1) : hash;
  if (raw === "" || !raw.startsWith("/")) return { view: "fleet", query: {} };
  const qi = raw.indexOf("?");
  const path = qi < 0 ? raw : raw.slice(0, qi);
  const search = qi < 0 ? "" : raw.slice(qi + 1);
  const parts = path.split("/").filter((p) => p !== "");
  if (parts.length === 0) return { view: "fleet", query: parseFleetQuery(search) };
  if (parts.length === 1 && parts[0] === "overview") return { view: "overview" };
  if (parts.length === 1 && parts[0] === "system") return { view: "system" };
  if (parts.length === 2 && parts[0] === "workorders") {
    const id = safeDecode(parts[1] ?? "");
    if (id !== "") return { view: "workorder", id };
  }
  return { view: "notfound", hash: raw };
}

export function parseFleetQuery(search: string): FleetQuery {
  const q: FleetQuery = {};
  const params = new URLSearchParams(search);
  for (const k of FLEET_KEYS) {
    const v = params.get(k);
    if (v !== null && v !== "") q[k] = v;
  }
  return q;
}

/** Search string for the API or the hash: known, non-empty keys only, in a fixed order. */
export function fleetSearch(query: FleetQuery): string {
  const params = new URLSearchParams();
  for (const k of FLEET_KEYS) {
    const v = query[k];
    if (v !== undefined && v !== "") params.set(k, v);
  }
  return params.toString();
}

export function linkTo(route: Route): string {
  switch (route.view) {
    case "fleet": {
      const s = fleetSearch(route.query);
      return s === "" ? "#/" : `#/?${s}`;
    }
    case "workorder":
      return `#/workorders/${encodeURIComponent(route.id)}`;
    case "overview":
      return "#/overview";
    case "system":
      return "#/system";
    case "notfound":
      return "#/";
  }
}

/** Fleet route from submitted filter fields. The cursor is dropped: a new filter starts at the newest page. */
export function routeFromForm(fields: Iterable<[string, string]>): Route {
  const query: FleetQuery = {};
  for (const [k, v] of fields) {
    if ((FLEET_KEYS as readonly string[]).includes(k) && k !== "cursor") {
      const val = v.trim();
      if (val !== "") query[k as FleetKey] = val;
    }
  }
  return { view: "fleet", query };
}

function safeDecode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return "";
  }
}
