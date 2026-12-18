// A tiny node tree between the views and the DOM (S41-7). Text is always a string leaf and always becomes a DOM
// text node, so a value from the API can never become markup. No HTML parsing exists anywhere in the app.

export type Attrs = Record<string, string | number | boolean | undefined>;
export interface VElement {
  tag: string;
  attrs: Attrs;
  children: VNode[];
}
export type VNode = VElement | string;

/** Only these tags can be created: a bug in a view cannot make a script, iframe or style element. */
const TAGS = new Set([
  "a", "button", "caption", "code", "dd", "div", "dl", "dt", "fieldset", "form", "h1", "h2", "h3", "input", "label",
  "legend", "li", "nav", "ol", "option", "p", "section", "select", "span", "strong", "table", "tbody", "td", "tfoot", "th", "thead", "time", "tr",
  "ul",
]);

export function h(tag: string, attrs: Attrs = {}, ...children: (VNode | undefined | false)[]): VElement {
  if (!TAGS.has(tag)) throw new Error(`tag <${tag}> is not allowed`);
  return { tag, attrs, children: children.filter((c): c is VNode => c !== undefined && c !== false) };
}

export function safeTrace(value: unknown): value is string {
  return typeof value === "string" && /^http:\/\/(localhost|127\.0\.0\.1):16686\/trace\/[a-f0-9]{32}$/.test(value);
}

/** Links besides local Jaeger traces that the console may emit: its own routes, and GitHub pull requests of a well-formed owner/name. */
const SAFE_HREF =
  /^(#\/|https:\/\/github\.com\/[A-Za-z0-9_][A-Za-z0-9_.-]*\/[A-Za-z0-9_][A-Za-z0-9_.-]*\/pull\/[0-9]+$)/;

export function diagnostic(value: unknown): value is string {
  return typeof value === "string" && (
    /^http:\/\/(localhost|127\.0\.0\.1):8233(\/namespaces\/[\w-][\w.-]*\/workflows\/[\w-][\w.-]*)?$/.test(value) ||
    /^http:\/\/(localhost|127\.0\.0\.1):16686\/search\?lookback=7d&service=factory-agent&tags=%7B%22factory\.work_order_id%22%3A%22[\w-][\w.-]*%22%7D$/.test(value)
  );
}

export function attrAllowed(name: string, value: string): boolean {
  if (!/^[a-z][a-z0-9-]*$/.test(name)) return false;
  if (name.startsWith("on") || name === "style" || name === "srcdoc" || name === "src") return false;
  if (name === "href") return SAFE_HREF.test(value) || safeTrace(value) || diagnostic(value);
  return true;
}

/** The slice of Document that toDom uses, so tests can pass a fake. */
export interface ElLike<N> {
  setAttribute(name: string, value: string): void;
  append(...nodes: N[]): void;
}
export interface DocLike<N> {
  createElement(tag: string): N & ElLike<N>;
  createTextNode(text: string): N;
}

export function toDom<N>(doc: DocLike<N>, node: VNode): N {
  if (typeof node === "string") return doc.createTextNode(node);
  const el = doc.createElement(node.tag);
  for (const [name, raw] of Object.entries(node.attrs)) {
    if (raw === undefined || raw === false) continue;
    const value = raw === true ? "" : String(raw);
    if (!attrAllowed(name, value)) continue;
    el.setAttribute(name, value);
  }
  el.append(...node.children.map((c) => toDom(doc, c)));
  return el;
}

/** Plain text of a tree, for tests and the document title. */
export function textOf(node: VNode): string {
  return typeof node === "string" ? node : node.children.map(textOf).join(" ");
}

/** All elements of a tree matching a predicate, depth first. */
export function findAll(node: VNode, pred: (e: VElement) => boolean): VElement[] {
  if (typeof node === "string") return [];
  return [...(pred(node) ? [node] : []), ...node.children.flatMap((c) => findAll(c, pred))];
}
