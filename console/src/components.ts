// Custom elements (standard web components, light DOM so the one stylesheet applies). Each view is its own element;
// <sf-app> picks the element for the current route from VIEW_TAGS. This file is the only one that touches the DOM.
import { ApiError, createApi, type Api } from "./api.js";
import { linkTo, parseHash, routeFromForm, VIEW_TAGS, type Route } from "./router.js";
import { toDom, type VNode } from "./vnode.js";
import { fleetView, notFoundView, systemView, workOrderView, type Loaded } from "./views.js";

const api: Api = createApi((input, init) => fetch(input, { ...init, credentials: "same-origin" }));

async function load<T>(p: Promise<T>): Promise<Loaded<T>> {
  try {
    return { ok: true, data: await p };
  } catch (e) {
    return { ok: false, error: e instanceof ApiError ? e : new ApiError(0, "Unexpected error") };
  }
}

/** Base class: subclasses say how to fetch and render; this class mounts the tree and wires the few interactions. */
abstract class SfView extends HTMLElement {
  private token = 0;
  route: Route = { view: "fleet", query: {} };

  connectedCallback(): void {
    void this.refresh();
  }

  protected abstract build(route: Route): Promise<VNode>;

  async refresh(): Promise<void> {
    const mine = ++this.token;
    this.setAttribute("aria-busy", "true");
    const tree = await this.build(this.route);
    if (mine !== this.token) return; // a newer navigation replaced this one
    this.replaceChildren(toDom(document, tree));
    this.removeAttribute("aria-busy");
    this.wire();
    document.title = `${this.querySelector("h1")?.textContent ?? "Console"} - Factory Console`;
    this.querySelector<HTMLElement>("#view-heading")?.focus();
  }

  private wire(): void {
    this.querySelector("[data-action=retry]")?.addEventListener("click", () => void this.refresh());
    const form = this.querySelector<HTMLFormElement>("form[data-sf-filter]");
    form?.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const fields: [string, string][] = [];
      for (const [k, v] of new FormData(form)) if (typeof v === "string") fields.push([k, v]);
      location.hash = linkTo(routeFromForm(fields));
    });
  }
}

class SfFleet extends SfView {
  protected override async build(route: Route): Promise<VNode> {
    const query = route.view === "fleet" ? route.query : {};
    return fleetView(query, await load(api.listWorkOrders(query)));
  }
}

class SfWorkOrder extends SfView {
  protected override async build(route: Route): Promise<VNode> {
    if (route.view !== "workorder") return notFoundView();
    const [record, timeline] = await Promise.all([load(api.getWorkOrder(route.id)), load(api.getTimeline(route.id))]);
    return workOrderView(route.id, record, timeline);
  }
}

class SfSystem extends SfView {
  protected override async build(): Promise<VNode> {
    return systemView(await load(api.getSystem()));
  }
}

class SfNotFound extends SfView {
  protected override async build(): Promise<VNode> {
    return notFoundView();
  }
}

/** The router host: renders the element for the current hash and re-renders on hashchange. */
class SfApp extends HTMLElement {
  connectedCallback(): void {
    window.addEventListener("hashchange", () => this.show());
    this.show();
  }

  private show(): void {
    const route = parseHash(location.hash);
    const view = document.createElement(VIEW_TAGS[route.view]) as SfView;
    view.route = route;
    this.replaceChildren(view);
    for (const a of document.querySelectorAll("nav[aria-label=Primary] a")) {
      const target = parseHash(a.getAttribute("href") ?? "");
      const here = target.view === route.view || (target.view === "fleet" && route.view === "workorder");
      if (here) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    }
  }
}

export function defineComponents(): void {
  customElements.define("sf-app", SfApp);
  customElements.define("sf-fleet", SfFleet);
  customElements.define("sf-workorder", SfWorkOrder);
  customElements.define("sf-system", SfSystem);
  customElements.define("sf-notfound", SfNotFound);
  // Without script the page would be empty, and the skip link must not change the route.
  document.querySelector<HTMLAnchorElement>("a.skip")?.addEventListener("click", (ev) => {
    ev.preventDefault();
    document.getElementById("main")?.focus();
  });
}
