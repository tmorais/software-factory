# Spec 41: Console v1 web app

| Field | Value |
|---|---|
| Issue | #41 (sub-issue of #36) |
| Pillar / ADR | P10 / ADR-0023, ADR-0015, ADR-0020 |
| Status | Implemented |

## Problem
The v0 console is server-rendered inside factoryd. ADR-0015 asks for a standalone web app (P10-D06) that reads the
`/v1` read model, so the UI can grow (live refresh, stats, agent runs, queue) without growing the control plane.
The owner chose the stack on 2026-12-13 (ADR-0023): plain TypeScript and standard web components, compiled by `tsc`
to native ES modules with no bundler, served by Caddy, which also reverse-proxies `/v1` to factoryd so the app is
same-origin.

## Scope
- **In:** a read-only web app in `console/` with three views (Fleet list, Work Order page with timeline, System),
  a hash router with deep links, an image (`deploy/docker/console.Dockerfile`), a Caddyfile, a Compose service
  `console`, `make test-console`, CI image and egress checks, docs.
- **Out:** live SSE refresh (#40), stats tiles (#39), agent runs (#42), queue (#43), retiring the v0 `/console`
  pages (#44). Views are separate custom elements registered in one route table, so those features add a route or a
  component and touch no existing view.

## Contract
- **Routes (hash based, so a reload needs no server rewrite):**
  - `#/` Fleet. Query keys: `status`, `class`, `repo`, `limit`, `cursor`, passed through to `GET /v1/workorders`.
  - `#/workorders/<id>` Work Order page: `GET /v1/workorders/{id}` and `GET /v1/workorders/{id}/timeline`.
  - `#/system` System: `GET /v1/system`.
  - Anything else renders a "not found" view.
- **Static files:** `index.html`, `style.css`, `js/*.js` (ES modules) served by Caddy from `/srv`. `/healthz` answers 200.
- **Proxy:** `GET`/`HEAD` on `/v1/*` go to `factoryd:8080`; every other method on `/v1/*` gets 405. The console never
  writes (ADR-0015).
- **Headers (every response):** `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self';
  img-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`.
- **Compose:** service `console` (profile `app`) on the new `internal: true` network `console-net` with factoryd and
  `host-edge`; no proxy, no `default` network. `host-edge` publishes `127.0.0.1:${FACTORY_CONSOLE_PORT:-8088}`.
- **Image:** multi-stage. Node builds (`npm ci --ignore-scripts`, `tsc`), a pinned Caddy runtime serves. `USER 10001`,
  read-only rootfs, `cap_drop: ALL`, `no-new-privileges`.
- **Make:** `make test-console` (`npm ci && tsc && node --test`).

## Scenarios

### S41-1: Fleet list renders from /v1/workorders
- **Given** `/v1/workorders` returns two items
- **When** the Fleet view is built from the response
- **Then** the table has one row per item with id (linking to `#/workorders/<id>`), repo, class, autonomy, status,
  Temporal status and updated time, and the API client requested `/v1/workorders` with the query from the route
- **Test level:** unit (`node:test` on compiled JS)

### S41-2: Filters and paging
- **Given** the route `#/?status=running&class=bugfix&repo=acme/api&limit=20` and a response with `next_cursor`
- **When** the Fleet view is built
- **Then** the filter form shows the values, the API query carries exactly those keys (and drops empty or unknown
  ones), and the "Older" link is `#/?...&cursor=<next_cursor>`; with no `next_cursor` there is no "Older" link
- **Test level:** unit

### S41-3: Work Order page shows the record and the timeline
- **Given** a record with live run state and a timeline of events
- **When** the Work Order view is built
- **Then** it shows status, reason, repo, class, autonomy, spend against budget, auto-fixes, branch, PR, head and
  merge SHA, risk, approver, and the timeline events in order with their attributes; a timeline whose `source` is
  not `audit` says why it is empty
- **Test level:** unit

### S41-4: System view
- **Given** `/v1/system` returns kill-switch states and component health
- **When** the System view is built
- **Then** each work class shows killed or not (with reason or error), and each component shows OK or failing with detail
- **Test level:** unit

### S41-5: Deep links restore the view
- **Given** any of the URLs above
- **When** the page loads or reloads with that hash
- **Then** the router parses it to the same route (view, id, query), and building a link from a route and parsing it
  back is the identity, including ids and values with special characters
- **Test level:** unit (round trip); manual via Compose

### S41-6: API error and empty state
- **Given** the API answers 404, 500 or 400 with `{"error": ...}`, or cannot be reached, or returns no items
- **When** a view is built
- **Then** the user sees the error message and status (with a retry link) or an explicit empty state, never a blank page or a
  raw stack trace
- **Test level:** unit

### S41-7: Values are text, never HTML
- **Given** API values such as `<img src=x onerror=alert(1)>` in ids, repos, reasons and timeline attributes
- **When** views are built and mounted
- **Then** every value is a string leaf turned into a DOM text node; no source file uses `innerHTML`, `outerHTML`,
  `insertAdjacentHTML`, `document.write`, `eval` or `new Function`; links are built only from validated parts
  (`#/...` routes, `https://github.com/<owner/name>/pull/<n>`), and a hostile repo never becomes a link
- **Test level:** unit plus a source scan

### S41-8: Caddy serves the assets, proxies /v1 and sends the CSP
- **Given** the console container is running
- **When** `/`, `/js/main.js`, `/healthz` and `/v1/system` are requested, and `POST /v1/workorders`
- **Then** the first three are served by Caddy, `/v1/system` returns factoryd's JSON, the POST gets 405, and every
  response carries the CSP above (no `unsafe-inline`, no other origin); the app's code has no `fetch` to an absolute URL
- **Test level:** unit (no absolute URLs in code, Caddyfile directives) and compose-demo (`make up-app`, curl)

### S41-9: Container hardening and no egress
- **Given** the image and the Compose service
- **When** the container runs
- **Then** it runs as uid 10001 with a read-only rootfs, `cap_drop: ALL` and `no-new-privileges`, sits only on an
  internal network, has no proxy variables, and `scripts/egress-check.sh` shows direct connects to the internet and
  DNS for external names fail from inside it
- **Test level:** CI `images` job (uid, files) and `egress` job (`make egress-check`)

### S41-10: Reachable only on 127.0.0.1 via host-edge
- **Given** `make up-app`
- **When** the published ports are inspected
- **Then** the console's port is bound by `host-edge` on 127.0.0.1 only; the `console` service publishes nothing itself
- **Test level:** compose-demo (`docker compose port`, curl), CI `egress` job

### S41-11: Accessibility basics
- **Given** the built views and `index.html`
- **When** inspected
- **Then** the page has `lang`, a title, a skip link and landmark elements (`header`, `nav`, `main`); tables have a
  caption and `th scope`; every form control has a label; the status is conveyed by text, not colour only; focus
  styles are not removed; the active route moves focus to the main heading after navigation
- **Test level:** unit on the view trees and on `index.html`

## Non-functional
- No authentication (loopback only, as v0; ADR-0015). The console only reads, and relays `GET`/`HEAD`.
- Zero runtime npm dependencies; `typescript` is the only devDependency, pinned, with a committed lockfile (ADR-0023).
- Page size limits come from the API: list at most 200 rows per page; timeline at most 500 events.
- Redaction stays in factoryd (ADR-0015 rule 3); the console shows what `/v1` returns and adds no fields.
- Factoryd down: Caddy answers 502; the app shows the error state, the static shell still loads.

## Open questions
None. Port 8088 and the hash router are implementation choices recorded in ADR-0023.
