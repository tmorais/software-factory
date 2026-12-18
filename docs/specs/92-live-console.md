# Spec 92: Live Fleet and Work Order refresh

| Field | Value |
|---|---|
| Issue | [#92](https://github.com/tmorais/software-factory/issues/92) |
| Pillar / ADR | P10; ADR-0015, ADR-0023, ADR-0024; builds on spec 40 (`/v1/events`) and spec 41 (Console v1) |
| Status | Draft |
| Test level | unit (`node:test` on compiled JS); live browser checks are run by the owner |

## Problem
The Console shows what it fetched when the page opened. An operator has to reload to see a status change, which misses
the ADR-0015 fitness function: a status change is visible within five seconds.

## Scope
- **In:** one native `EventSource` on `GET /v1/events` (same origin, through Caddy), used only as an invalidation
  signal; refetch of the current Fleet query or the open Work Order with its timeline; reconcile on open, `resync` and
  reconnect; a status strip with the connection state and last sync time; in-place patching that keeps focus, drafts,
  filters and pagination.
- **Out:** server changes (none are needed, `docs/specs/40-sse-events.md`), write actions, new REST endpoints, a
  polyfill, WebSockets, v0 parity columns (#96).

## Contract
`GET /v1/events` (spec 40) is invalidation only: `event: status` with a JSON `data` whose `id` is the Work Order id
(distinct from the SSE `id:` cursor), and `event: resync` when the server skipped changes. The Console reconciles
against `GET /v1/workorders?<route query>` or `GET /v1/workorders/{id}` plus `/timeline`. No new endpoints, headers or
flags. The timeline comes from audit, as in spec 41.

## Design
- **Invalidation, not state.** Event payloads are never rendered. An event with id `X` means "refetch"; `resync`, an
  unparseable payload and every open mean "refetch everything". The REST snapshot is the only authority, so a Work
  Order that left the filter, a burst that was collapsed and an event lost in a gap all heal on the next snapshot.
- **Coalescing.** Signals are delivered at most once per second (trailing edge). `open` reconciles immediately.
  1 s plus the 1 s server poll stays inside the 5 s target.
- **Fleet** refetches the same URL the route describes (`status`, `class`, `repo`, `limit`, `cursor`), so filters and
  the page stay exactly as the operator left them. A row that no longer matches simply is not in the response. The
  list is not extended with unfiltered events.
- **Detail** refetches only when the event id equals the open Work Order (or on "all"), together with the timeline.
  It also polls every 15 s, since audit entries are not events.
- **Patching.** `<sf-app>` owns the stream and a status strip; `<sf-fleet>` and `<sf-workorder>` swap only their
  `[data-live]` region. The heading, the filter form and its unsubmitted text are never replaced, and a background
  refresh never moves focus to the heading (only navigation does). If focus was on a link in the region, it stays on
  the same link, else moves to the next surviving link, else the previous, else the table caption.
- **Staleness.** A response is applied only if it belongs to the newest trigger and the view is still mounted. A failed
  refetch keeps the old data, says so in the strip and retries after 5 s.
- **Connection.** `live` on open; `reconnecting` while the browser retries; if the browser closes the stream (503 at the
  32-stream cap, 400 for a stale `Last-Event-ID`), state is `unavailable`, the view polls every 5 s and a fresh stream
  is opened with backoff 5, 10, 20, 30 s. A fresh `EventSource` carries no `Last-Event-ID`.
- **Accessibility.** State is words plus a glyph, never colour alone. The strip's state text is a polite status
  region that changes only when the state changes; changes are announced as one digest ("3 work orders updated")
  after 2 s of quiet. Changed rows carry a text badge `updated` until the next snapshot. No timers move focus.
- **Security.** Read-only: GET only, same origin, CSP unchanged (`connect-src 'self'`). Payload fields other than `id`
  are ignored, so no prompt, credential or tool argument can reach the DOM through the stream.

## Scenarios
Owner-run live acceptance (browser against the Compose stack) maps onto the unit scenarios below: status change within
5 s in two tabs, with the detail timeline from audit (S92-1, S92-3, S92-8); filtered exit with an unsaved filter
draft, focus and page intact (S92-2, S92-6, S92-7); reconnect or `resync` marks data stale until a fresh snapshot
(S92-5); a burst with an older response after navigation renders only the newest (S92-2, S92-4). These browser
checks are not part of this PR's tests.

### S92-1: Open, status event and resync trigger a reconcile
- **Given** a started channel and a fake stream
- **When** the stream opens, a `status` event arrives, then a `resync` event arrives
- **Then** state is `live`; open signals `all` immediately; the status event signals its id after the coalescing
  window; `resync` signals `all`; an event with an unparseable payload signals `all`
- **Test level:** unit

### S92-2: A burst is coalesced and refetches stay on the current query
- **Given** 50 status events for 3 ids within one window
- **When** the window ends
- **Then** exactly one signal is delivered with those 3 ids; ids are never rendered; the Fleet refetch uses the route's
  query unchanged, including `cursor` and `limit`; a row that left the filter is absent from the next snapshot
- **Test level:** unit

### S92-3: Detail refetches only its own Work Order
- **Given** the Work Order page for `wo-1` is open
- **When** signals name `wo-2`, then `wo-1`, then `all`
- **Then** only the second and third concern it
- **Test level:** unit

### S92-4: A stale response never overwrites a newer one
- **Given** two overlapping refetches where the older resolves last
- **When** both settle
- **Then** only the newer is applied; `cancel()` (navigation) discards a response still in flight; a failed refetch
  applies nothing, reports failure and retries; the retry is cancelled on navigation
- **Test level:** unit

### S92-5: Disconnect shows stale state, polls, and recovers
- **Given** a live channel
- **When** the browser retries (error with `readyState` 0), then gives up (`readyState` 2, as for a 503 or a 400)
- **Then** state goes `reconnecting`, then `unavailable`; `all` is signalled every 5 s; the strip says since when the
  data is stale; a fresh stream is opened after the backoff; when it opens, polling stops, state is `live` and an
  immediate `all` reconcile follows; an error on an old stream after a new one opened is ignored; `stop()` leaves no timers
- **Test level:** unit

### S92-6: Focus survives a refresh
- **Given** focus on a Work Order link in the table
- **When** the rows are replaced
- **Then** focus stays on the same link; if it is gone, it moves to the next surviving link, else the previous, else
  none (the caller focuses the caption)
- **Test level:** unit

### S92-7: Only changed rows are marked, and the page carries a live region
- **Given** two snapshots where one row's status changed, one was added and one left
- **When** the signatures are diffed and the Fleet view is built with the result
- **Then** the changed and the added id are in the set, the departed one too, the badge text `updated` is on exactly
  the changed rows, the filter form is outside `[data-live]`, and the table caption is focusable
- **Test level:** unit

### S92-8: Strip text and announcements are plain words
- **Given** each connection state
- **When** the strip text is produced
- **Then** it names the state in words, shows the stale-since and last-synced times in UTC, says when the last refresh
  failed, and a burst of changes produces one digest line with the right plural
- **Test level:** unit

### S92-9: The stream is same-origin and read-only
- **Given** the CSP in the Caddyfile and the compiled JS
- **When** inspected
- **Then** `connect-src 'self'` is unchanged, the app opens `/v1/events` only, and uses no `fetch` method but GET
- **Test level:** unit

### S92-7b: Recovery from an error render replaces the whole view
- **Given** the first load failed, so the screen shows the error heading
- **When** a later refresh succeeds
- **Then** the view is replaced whole (heading and title included), not patched; `toDom` keeps `data-live` and the
  caption `tabindex="-1"` that the patch relies on
- **Test level:** unit for the `toDom` attributes; the replace-whole rule lives in the DOM class and is an owner-run
  browser check

## Non-functional
- Read-only: GET and the same-origin stream only; CSP `connect-src 'self'` unchanged; only `id` is read from an event.
- Bounds: one stream per tab (server cap 32); at most one refetch per second from events; 5 s polling only while the
  stream is unavailable; detail polls every 15 s; no unbounded buffers (a pending set holds ids for one second).
- Unavailable dependencies are shown: the strip names the stream state; a failed refetch says it is showing previous data.

## Open questions
None.
