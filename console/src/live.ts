// Live refresh (S92-*). DOM-free, so node:test can drive it with a fake EventSource and fake timers.
// /v1/events is an invalidation signal only (ADR-0015, spec 40): an event never carries state, it just says "refetch".
// The REST snapshot stays the authority, which is why a filtered exit, a collapsed burst or a missed event all heal.

export type LiveState = "connecting" | "live" | "reconnecting" | "unavailable";

/** The slice of EventSource that is used. readyState: 0 connecting, 1 open, 2 closed (the browser gave up). */
export interface SourceLike {
  readonly readyState: number;
  addEventListener(type: string, listener: (ev: { data?: unknown }) => void): void;
  close(): void;
}

export interface Clock {
  setTimer(fn: () => void, ms: number): unknown;
  clearTimer(handle: unknown): void;
}

/** Which Work Orders changed, or "all" when the stream cannot say (open, resync, unparseable event). */
export type Signal = ReadonlySet<string> | "all";

export const COALESCE_MS = 1000;
export const POLL_MS = 5000;
export const RETRY_MS = [5000, 10000, 20000, 30000] as const;

export interface LiveOptions extends Clock {
  open(url: string): SourceLike;
  onState(state: LiveState): void;
  onSignal(signal: Signal): void;
}

/** One stream per app. Opens, coalesces events into at most one signal per second, and recovers on its own. */
export class LiveChannel {
  private source: SourceLike | undefined;
  private pending: Set<string> | "all" | undefined;
  private flushTimer: unknown;
  private pollTimer: unknown;
  private retryTimer: unknown;
  private attempt = 0;
  private stopped = true;

  constructor(private readonly o: LiveOptions) {}

  start(): void {
    this.stopped = false;
    this.o.onState("connecting");
    this.connect();
  }

  stop(): void {
    this.stopped = true;
    this.source?.close();
    this.source = undefined;
    for (const t of [this.flushTimer, this.pollTimer, this.retryTimer]) if (t !== undefined) this.o.clearTimer(t);
    this.flushTimer = this.pollTimer = this.retryTimer = undefined;
    this.pending = undefined;
  }

  private connect(): void {
    const src = this.o.open("/v1/events");
    this.source = src;
    src.addEventListener("open", () => {
      if (this.source !== src) return;
      this.attempt = 0;
      this.stopPolling();
      this.o.onState("live");
      // Reconcile on every open, reconnects included: the browser replays from Last-Event-ID, but a collapsed or lost
      // event is only repaired by a snapshot.
      this.queue(undefined, true);
    });
    src.addEventListener("status", (ev) => {
      if (this.source === src) this.queue(parseStatus(ev.data));
    });
    src.addEventListener("resync", () => {
      if (this.source === src) this.queue(undefined);
    });
    src.addEventListener("error", () => {
      if (this.source !== src) return;
      if (src.readyState === 2) this.giveUp(src);
      else this.o.onState("reconnecting"); // the browser is retrying by itself (retry: 3000)
    });
  }

  /** The browser stopped retrying (503 at the stream cap, a 400 for a stale Last-Event-ID, a bad content type). */
  private giveUp(src: SourceLike): void {
    src.close();
    this.source = undefined;
    this.o.onState("unavailable");
    this.stopPolling();
    const poll = (): void => {
      this.o.onSignal("all");
      this.pollTimer = this.o.setTimer(poll, POLL_MS);
    };
    this.pollTimer = this.o.setTimer(poll, POLL_MS);
    const delay = RETRY_MS[Math.min(this.attempt, RETRY_MS.length - 1)] ?? 30000;
    this.attempt++;
    // A fresh EventSource has no Last-Event-ID, which is what a 400 for a stale one needs.
    this.retryTimer = this.o.setTimer(() => {
      this.retryTimer = undefined;
      if (!this.stopped) this.connect();
    }, delay);
  }

  private stopPolling(): void {
    if (this.pollTimer !== undefined) this.o.clearTimer(this.pollTimer);
    this.pollTimer = undefined;
  }

  /** Collect ids and deliver them once per COALESCE_MS, on the trailing edge. `now` skips the wait. */
  private queue(id: string | undefined, now = false): void {
    if (id === undefined || this.pending === "all") this.pending = "all";
    else {
      this.pending ??= new Set();
      this.pending.add(id);
    }
    if (now) return this.flush();
    this.flushTimer ??= this.o.setTimer(() => this.flush(), COALESCE_MS);
  }

  private flush(): void {
    if (this.flushTimer !== undefined) this.o.clearTimer(this.flushTimer);
    this.flushTimer = undefined;
    const p = this.pending;
    this.pending = undefined;
    if (p !== undefined && !this.stopped) this.o.onSignal(p);
  }
}

/**
 * A background refresh may swap just the [data-live] region only when the screen shows a good render. After an error
 * render the heading and title are the error's, so recovery replaces the whole view.
 */
export function canPatch(shownOk: boolean, mounted: boolean, fresh: boolean): boolean {
  return shownOk && mounted && fresh;
}

/** Whether a signal concerns one Work Order: "all" always does, a set only when it names the order (E5). */
export function touches(signal: Signal, id: string): boolean {
  return signal === "all" || signal.has(id);
}

/** The event id, or undefined when the payload is not the documented JSON. Never rendered, only compared. */
export function parseStatus(data: unknown): string | undefined {
  if (typeof data !== "string") return undefined;
  try {
    const v: unknown = JSON.parse(data);
    if (typeof v === "object" && v !== null && !Array.isArray(v)) {
      const id = (v as Record<string, unknown>)["id"];
      if (typeof id === "string" && id !== "") return id;
    }
  } catch {
    // fall through: a parse failure means "refetch everything"
  }
  return undefined;
}

export type Snapshot<T> = { ok: true; value: T } | { ok: false };

export interface ReconcilerOptions<T> extends Clock {
  fetch(): Promise<Snapshot<T>>;
  apply(value: T): void;
  onResult(ok: boolean): void;
  retryMs: number;
}

/** Runs refetches and renders only the newest one (S92-4). A failed refetch keeps the old data and retries. */
export class Reconciler<T> {
  private seq = 0;
  private retry: unknown;

  constructor(private readonly o: ReconcilerOptions<T>) {}

  async trigger(): Promise<void> {
    this.cancel();
    const mine = this.seq;
    let snap: Snapshot<T>;
    try {
      snap = await this.o.fetch();
    } catch {
      snap = { ok: false };
    }
    if (mine !== this.seq) return; // a newer trigger or a navigation replaced this one
    if (snap.ok) this.o.apply(snap.value);
    else this.retry = this.o.setTimer(() => void this.trigger(), this.o.retryMs);
    this.o.onResult(snap.ok);
  }

  /** Discards any response still in flight and any scheduled retry. */
  cancel(): void {
    this.seq++;
    if (this.retry !== undefined) this.o.clearTimer(this.retry);
    this.retry = undefined;
  }
}

/** Ids whose signature differs between two snapshots, including ids that appeared or disappeared. */
export function diffSigs(prev: ReadonlyMap<string, string>, next: ReadonlyMap<string, string>): Set<string> {
  const changed = new Set<string>();
  for (const [id, sig] of next) if (prev.get(id) !== sig) changed.add(id);
  for (const id of prev.keys()) if (!next.has(id)) changed.add(id);
  return changed;
}

/**
 * Which link keeps keyboard focus after a refresh replaced the rows. The same link if it survived, else the next one
 * that did, else the previous one, else undefined (the caller focuses the table caption).
 */
export function nextFocus(before: readonly string[], focused: string, after: readonly string[]): string | undefined {
  const keep = new Set(after);
  if (keep.has(focused)) return focused;
  const i = before.indexOf(focused);
  if (i < 0) return undefined;
  return before.slice(i + 1).find((k) => keep.has(k)) ?? before.slice(0, i).reverse().find((k) => keep.has(k));
}

export interface StripInput {
  state: LiveState;
  /** When the data stopped being current, or undefined while it is. */
  staleSince: number | undefined;
  lastSynced: number | undefined;
  /** A refetch failed while the stream was up: the screen still shows the previous snapshot. */
  refreshFailed: boolean;
}

export function clock(ms: number): string {
  return `${new Date(ms).toISOString().slice(11, 19)} UTC`;
}

/** Text for the status strip (states are words, never colour alone) and for the "last synced" line. */
export function stripText(i: StripInput): { state: string; synced: string } {
  const synced = i.lastSynced === undefined ? "Not synced yet" : `Last synced ${clock(i.lastSynced)}`;
  const stale = i.staleSince === undefined ? "" : ` Stale since ${clock(i.staleSince)}.`;
  switch (i.state) {
    case "connecting":
      return { state: "Connecting to live updates.", synced };
    case "live":
      return {
        state: i.refreshFailed ? "Live, but the last refresh failed. Showing the previous data." : "Live.",
        synced,
      };
    case "reconnecting":
      return { state: `Reconnecting, data may be stale.${stale}`, synced };
    case "unavailable":
      return { state: `Live updates unavailable, refreshing every 5 seconds.${stale}`, synced };
  }
}

export function updatedText(count: number): string {
  return count === 1 ? "1 work order updated" : `${count} work orders updated`;
}

/** Collects change counts and releases one summary after a quiet period, so a burst is announced once (S92-4). */
export class Digest {
  private count = 0;
  private timer: unknown;

  constructor(
    private readonly c: Clock,
    private readonly quietMs: number,
    private readonly say: (text: string) => void,
  ) {}

  add(n: number): void {
    if (n <= 0) return;
    this.count += n;
    if (this.timer !== undefined) this.c.clearTimer(this.timer);
    this.timer = this.c.setTimer(() => {
      this.timer = undefined;
      const n = this.count;
      this.count = 0;
      this.say(updatedText(n));
    }, this.quietMs);
  }

  stop(): void {
    if (this.timer !== undefined) this.c.clearTimer(this.timer);
    this.timer = undefined;
    this.count = 0;
  }
}
