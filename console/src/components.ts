// Custom elements (standard web components, light DOM so the one stylesheet applies). Each view is its own element;
// <sf-app> picks the element for the current route from VIEW_TAGS. This file is the only one that touches the DOM.
import { ApiError, createApi, type Api } from "./api.js";
import { linkTo, parseHash, routeFromForm, VIEW_TAGS, type Route } from "./router.js";
import { toDom, type VNode } from "./vnode.js";
import {
  Digest,
  LiveChannel,
  Reconciler,
  diffSigs,
  nextFocus,
  stripText,
  touches,
  type Clock,
  type LiveState,
  type Signal,
} from "./live.js";
import { fleetView, notFoundView, overviewView, systemView, workOrderView, type Loaded } from "./views.js";

const api: Api = createApi((input, init) => fetch(input, { ...init, credentials: "same-origin" }));

async function load<T>(p: Promise<T>): Promise<Loaded<T>> {
  try {
    return { ok: true, data: await p };
  } catch (e) {
    return { ok: false, error: e instanceof ApiError ? e : new ApiError(0, "Unexpected error") };
  }
}

/** What a view fetched: the tree to show, whether every request succeeded, and a signature per Work Order. */
interface Built {
  ok: boolean;
  tree: VNode;
  sig: ReadonlyMap<string, string> | undefined;
  changed: ReadonlySet<string>;
  /** What to show instead of `tree` once a later refresh fails; absent keeps `tree` on screen. */
  stale?: VNode | undefined;
}
const NONE: ReadonlySet<string> = new Set();
const timers: Clock = {
  setTimer: (fn, ms) => setTimeout(fn, ms),
  clearTimer: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
};

/** Detail pages also poll, so audit entries written after the last status event still show up (L4). */
const DETAIL_POLL_MS = 15000;
const RETRY_FAILED_MS = 5000;
const OVERVIEW_POLL_MS = 30000;
const SYSTEM_POLL_MS = 30000;

/** Base class: subclasses say how to fetch and render; this class mounts the tree and wires the few interactions. */
abstract class SfView extends HTMLElement {
  private token = 0;
  private dirty = false;
  /** Whether the render on screen is a success; an error render must be replaced whole on recovery. */
  private shownOk = false;
  /** Pending stale render of the snapshot on screen; shown once, so retries do not announce it again. */
  private stale: VNode | undefined;
  private poll: ReturnType<typeof setInterval> | undefined;
  /** Signatures of the snapshot on screen, so the next live refresh can tell which rows changed. */
  protected sigs: ReadonlyMap<string, string> | undefined;
  route: Route = { view: "fleet", query: {} };
  protected pollMs = 0;

  private readonly live = new Reconciler<Built>({
    ...timers,
    retryMs: RETRY_FAILED_MS,
    fetch: async () => {
      const built = await this.build(this.route, true);
      return built.ok ? { ok: true, value: built } : { ok: false };
    },
    apply: (built) => {
      this.patch(built.tree);
      this.shownOk = true;
      this.stale = built.stale;
      this.sigs = built.sig;
      this.announce(true, built.changed);
    },
    onResult: (ok) => {
      if (ok) return;
      if (this.stale !== undefined) this.patch(this.stale);
      this.stale = undefined;
      this.announce(false);
    },
  });

  connectedCallback(): void {
    // Delegated, so they survive a background refresh replacing the nodes inside.
    this.addEventListener("click", (ev) => {
      if ((ev.target as Element | null)?.closest("[data-action=retry]")) void this.refresh();
    });
    this.addEventListener("submit", (ev) => {
      const form = ev.target;
      if (!(form instanceof HTMLFormElement) || !form.hasAttribute("data-sf-filter")) return;
      ev.preventDefault();
      const fields: [string, string][] = [];
      for (const [k, v] of new FormData(form)) if (typeof v === "string") fields.push([k, v]);
      location.hash = linkTo(routeFromForm(fields));
    });
    if (this.pollMs > 0) this.poll = setInterval(() => this.signal("all"), this.pollMs);
    void this.refresh();
  }

  disconnectedCallback(): void {
    this.token++;
    this.live.cancel();
    clearInterval(this.poll);
  }

  protected abstract build(route: Route, live: boolean): Promise<Built>;

  /** Whether a stream signal concerns this view. Fleet: any change. Detail: only its own Work Order. */
  protected wants(_signal: Signal): boolean {
    return false;
  }

  /** Called by <sf-app> with the coalesced stream signal. */
  signal(signal: Signal): void {
    if (!this.wants(signal)) return;
    if (this.hasAttribute("aria-busy")) this.dirty = true; // the first load is in flight and may predate the change
    else void this.live.trigger();
  }

  /** Navigation-grade render: replaces the view and focuses the heading. */
  async refresh(): Promise<void> {
    const mine = ++this.token;
    this.live.cancel();
    this.setAttribute("aria-busy", "true");
    const built = await this.build(this.route, false);
    if (mine !== this.token) return; // a newer navigation replaced this one
    this.mount(toDom(document, built.tree) as HTMLElement, true);
    this.sigs = built.sig;
    this.shownOk = built.ok;
    this.stale = built.stale;
    this.removeAttribute("aria-busy");
    this.announce(built.ok);
    if (this.dirty) {
      this.dirty = false;
      void this.live.trigger();
    }
  }

  private mount(tree: HTMLElement, focusHeading: boolean): void {
    this.replaceChildren(tree);
    document.title = `${this.querySelector("h1")?.textContent ?? "Console"} - Factory Console`;
    if (focusHeading) this.querySelector<HTMLElement>("#view-heading")?.focus();
  }

  /**
   * Background render (S92-2). Only the [data-live] region is replaced: the heading, the filter form and what the user
   * typed in it stay. Focus on a link in the region follows the same link, else its neighbour, else the caption.
   */
  private patch(tree: VNode): void {
    const next = toDom(document, tree) as HTMLElement;
    const region = this.querySelector<HTMLElement>("[data-live]");
    const fresh = next.querySelector<HTMLElement>("[data-live]");
    if (!this.shownOk || region === null || fresh === null) {
      // Recovery from an error render, or a view without a region. Take focus to the heading only if it was in this view.
      this.mount(next, this.contains(document.activeElement));
      return;
    }
    const hrefs = (root: HTMLElement): string[] => [...root.querySelectorAll("a[href]")].map((a) => a.getAttribute("href") ?? "");
    const active = document.activeElement;
    const had = active instanceof HTMLElement && region.contains(active);
    const focused = had ? active.getAttribute("href") : null;
    const before = hrefs(region);
    region.replaceChildren(...fresh.childNodes);
    if (!had) return;
    const target = focused === null ? undefined : nextFocus(before, focused, hrefs(region));
    const link = [...region.querySelectorAll("a[href]")].find((a) => a.getAttribute("href") === target);
    (link instanceof HTMLElement ? link : (region.querySelector<HTMLElement>("caption") ?? region)).focus({ preventScroll: true });
  }

  private announce(ok: boolean, changed: ReadonlySet<string> = NONE): void {
    this.dispatchEvent(new CustomEvent<SyncDetail>("sf-sync", { bubbles: true, detail: { ok, changes: changed.size } }));
  }
}

export interface SyncDetail {
  ok: boolean;
  changes: number;
}

class SfFleet extends SfView {
  constructor() {
    super();
    this.addEventListener("keydown", (event) => {
      const region = event.target;
      if (!(region instanceof HTMLElement) || !region.matches("[data-live]") ||
          event.altKey || event.ctrlKey || event.metaKey || event.shiftKey ||
          region.scrollWidth <= region.clientWidth) return;
      if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
      event.preventDefault();
      region.scrollLeft += event.key === "ArrowRight" ? 80 : -80;
    });
  }

  protected override wants(): boolean {
    return true;
  }

  protected override async build(route: Route, live: boolean): Promise<Built> {
    const query = route.view === "fleet" ? route.query : {};
    const result = await load(api.listWorkOrders(query));
    if (!result.ok) return { ok: false, tree: fleetView(query, result), sig: undefined, changed: NONE };
    const sig = new Map(
      result.data.items.map((s) => [s.id, [s.status, s.updated_at, s.temporal?.status ?? ""].join("|")] as const),
    );
    const changed = live && this.sigs !== undefined ? diffSigs(this.sigs, sig) : NONE;
    return { ok: true, tree: fleetView(query, result, changed), sig, changed };
  }
}

class SfWorkOrder extends SfView {
  protected override pollMs = DETAIL_POLL_MS;

  protected override wants(signal: Signal): boolean {
    return this.route.view === "workorder" && touches(signal, this.route.id);
  }

  protected override async build(route: Route, live: boolean): Promise<Built> {
    if (route.view !== "workorder") return { ok: true, tree: notFoundView(), sig: undefined, changed: NONE };
    const [record, timeline, agent] = await Promise.all([
      load(api.getWorkOrder(route.id)), load(api.getTimeline(route.id)), load(api.getAgent(route.id)),
    ]);
    const tree = workOrderView(route.id, record, timeline, agent);
    if (!record.ok || !timeline.ok) return { ok: false, tree, sig: undefined, changed: NONE };
    const sig = new Map([[route.id, [record.data.status, record.data.updated_at, timeline.data.events.length].join("|")]]);
    return { ok: true, tree, sig, changed: live && this.sigs !== undefined ? diffSigs(this.sigs, sig) : NONE };
  }
}

/** Counts move on every status event and audit-derived figures can move without one, so it both listens and polls. */
class SfOverview extends SfView {
  protected override pollMs = OVERVIEW_POLL_MS;

  protected override wants(): boolean {
    return true;
  }

  protected override async build(): Promise<Built> {
    const result = await load(api.getStats());
    return { ok: result.ok, tree: overviewView(result), sig: undefined, changed: NONE };
  }
}

/** Kill flags emit no stream event, so this polls; "all" also covers reconnect and the polling fallback. */
class SfSystem extends SfView {
  protected override pollMs = SYSTEM_POLL_MS;

  protected override wants(signal: Signal): boolean {
    return signal === "all";
  }

  protected override async build(): Promise<Built> {
    const result = await load(api.getSystem());
    const stale = result.ok ? systemView(result, true) : undefined;
    return { ok: result.ok, tree: systemView(result), stale, sig: undefined, changed: NONE };
  }
}

class SfNotFound extends SfView {
  protected override async build(): Promise<Built> {
    return { ok: true, tree: notFoundView(), sig: undefined, changed: NONE };
  }
}

const DIGEST_QUIET_MS = 2000;

/**
 * The router host. It owns the one /v1/events stream (closed in disconnectedCallback, so navigation never leaves a
 * second one) and the status strip, and forwards each coalesced signal to the view on screen.
 */
class SfApp extends HTMLElement {
  private view: SfView | undefined;
  private channel: LiveChannel | undefined;
  private digest: Digest | undefined;
  private state: LiveState = "connecting";
  private staleSince: number | undefined;
  private lastSynced: number | undefined;
  private refreshFailed = false;
  private readonly ui = {
    icon: el("span", { "aria-hidden": "true", class: "live-icon" }),
    state: el("span", { role: "status", "aria-live": "polite", "aria-atomic": "true" }),
    synced: el("span", { class: "muted" }),
    summary: el("span", { role: "status", "aria-live": "polite", "aria-atomic": "true" }),
  };
  private readonly onHash = (): void => this.show();
  private readonly onSync = (ev: Event): void => {
    const d = (ev as CustomEvent<SyncDetail>).detail;
    this.refreshFailed = !d.ok;
    if (d.ok) {
      this.lastSynced = Date.now();
      this.staleSince = undefined; // a fresh snapshot landed, whatever the stream is doing
      this.digest?.add(d.changes);
    }
    this.paint();
  };

  connectedCallback(): void {
    const strip = el("p", { class: "live-strip" });
    strip.append(this.ui.icon, " ", this.ui.state, " ", this.ui.synced, " ", this.ui.summary);
    this.replaceChildren(strip);
    this.digest = new Digest(timers, DIGEST_QUIET_MS, (text) => {
      this.ui.summary.textContent = text;
    });
    this.channel = new LiveChannel({
      ...timers,
      open: (url) => new EventSource(url),
      onState: (state) => {
        // Data is stale from the moment the stream drops until a snapshot lands (L6).
        if (state !== "live" && this.state === "live") this.staleSince = Date.now();
        this.state = state;
        this.paint();
      },
      onSignal: (signal) => this.view?.signal(signal),
    });
    window.addEventListener("hashchange", this.onHash);
    this.addEventListener("sf-sync", this.onSync);
    this.paint();
    this.show();
    this.channel.start();
  }

  disconnectedCallback(): void {
    this.channel?.stop();
    this.digest?.stop();
    window.removeEventListener("hashchange", this.onHash);
    this.removeEventListener("sf-sync", this.onSync);
  }

  /** Text changes only when it differs, so the polite regions announce state changes and nothing else. */
  private paint(): void {
    const t = stripText({ state: this.state, staleSince: this.staleSince, lastSynced: this.lastSynced, refreshFailed: this.refreshFailed });
    const glyph = this.state === "live" ? "●" : this.state === "unavailable" ? "✕" : "◌";
    set(this.ui.icon, glyph);
    set(this.ui.state, t.state);
    set(this.ui.synced, t.synced);
  }

  private show(): void {
    const route = parseHash(location.hash);
    const view = document.createElement(VIEW_TAGS[route.view]) as SfView;
    view.route = route;
    this.view?.remove(); // its pending responses are dropped in disconnectedCallback
    this.view = view;
    this.append(view);
    for (const a of document.querySelectorAll("nav[aria-label=Primary] a")) {
      const target = parseHash(a.getAttribute("href") ?? "");
      const here = target.view === route.view || (target.view === "fleet" && route.view === "workorder");
      if (here) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    }
  }
}

function el(tag: string, attrs: Record<string, string>): HTMLElement {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  return e;
}

function set(e: HTMLElement, text: string): void {
  if (e.textContent !== text) e.textContent = text;
}

export function defineComponents(): void {
  customElements.define("sf-app", SfApp);
  customElements.define("sf-fleet", SfFleet);
  customElements.define("sf-workorder", SfWorkOrder);
  customElements.define("sf-overview", SfOverview);
  customElements.define("sf-system", SfSystem);
  customElements.define("sf-notfound", SfNotFound);
  // Without script the page would be empty, and the skip link must not change the route.
  document.querySelector<HTMLAnchorElement>("a.skip")?.addEventListener("click", (ev) => {
    ev.preventDefault();
    document.getElementById("main")?.focus();
  });
}
