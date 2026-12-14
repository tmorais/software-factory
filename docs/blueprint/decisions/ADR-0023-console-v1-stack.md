# ADR-0023 — Console v1 stack: TypeScript web components, no bundler, served by Caddy

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-13 |
| Deciders | Owner (decision of 2026-12-13, recorded on #41), Platform (local profile) |
| Pillars affected | P10 (observability and console) |
| Revisit trigger | The console needs client state or routing that custom elements make clumsy, `console/` gains a runtime npm dependency, or the image grows past 100 MB |

## Context
- ADR-0015 asks for a standalone Factory Console (P10-D06) on the `/v1` read model. The v0 pages live inside factoryd
  (`internal/api/console.go`, server-rendered, no JavaScript). Issue #41 delivers the standalone app.
- The console has no authentication, so it is published on `127.0.0.1` only, and every container that serves it stays on
  `internal: true` networks with no egress (ADR-0020, ADR-0014).
- The owner decided the stack on 2026-12-13: plain TypeScript, standard web components, no UI framework, `tsc` to
  native ES modules, no bundler, Caddy (Apache-2.0) serving static files and reverse-proxying `/v1` to factoryd.
- The supply chain should stay small: this repo is the control plane, and every runtime dependency is attack surface.

## Decision
We will build the console as plain TypeScript with standard web components, compiled by `tsc` to native ES modules,
and serve it from a Caddy container that also reverse-proxies `/v1` to factoryd, with Node used only at image build time.

- **Code:** `console/`, strict TypeScript, custom elements in the light DOM, a hash router, values always inserted as
  DOM text nodes (no `innerHTML`). Views are pure functions from API data to a small node tree, so unit tests run on
  Node's built-in `node:test` without a browser or DOM library.
- **Dependencies:** `typescript` is the only devDependency (pinned, lockfile committed). Zero runtime dependencies.
- **Serving:** Caddy, pinned tag, built as a multi-stage image (node build stage, Caddy runtime). Strict CSP
  (`default-src 'self'`, no inline script or style). `/v1` is proxied for `GET` and `HEAD` only.
- **Deployment:** Compose service `console` on a new `internal: true` network shared with factoryd; published on
  `127.0.0.1:8088` through `host-edge` like factoryd's 8080.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| TypeScript web components + Caddy (chosen) | One dev dependency, no bundler, tiny image, same-origin through the proxy, standard platform APIs | Hand-rolled routing and rendering; fewer ready components | n/a |
| React or Vue with Vite | Large ecosystem, ready components | Hundreds of transitive packages, a bundler, supply-chain surface | Owner decision |
| Keep extending Go templates in factoryd | No new stack | Couples the UI to the control plane; no path to live refresh and richer views | ADR-0015 asks for a standalone app |
| nginx or Go static server instead of Caddy | nginx is ubiquitous; Go reuses the toolchain | nginx needs more config for a non-root, read-only setup; Go server means code to maintain | Owner decision (Caddy) |

## Consequences
- **Positive:** a small, auditable front end; the console and factoryd release independently; the CSP can be strict
  because nothing is inline; the same-origin proxy needs no CORS.
- **Negative / costs:** a second image and a Node toolchain at build time; routing, rendering and form handling are ours.
- **Risks and mitigations:**
  - XSS through API values: views build text nodes only, a test scans sources for HTML sinks, and the CSP forbids inline script.
  - Caddy's file capability on its binary breaks under `cap_drop: ALL`: the Dockerfile strips it, and CI starts the image with the hardened flags.
  - The console proxies a read-only API without authentication: loopback only, `GET` and `HEAD` only (ADR-0015).

## Fitness function
- `console/package.json` has no `dependencies`, and `devDependencies` is exactly `typescript` (checked by a `make test-console` test).
- No source file under `console/src` uses an HTML sink (`innerHTML`, `insertAdjacentHTML`, `document.write`, `eval`).
- The console image is at most 100 MB, runs as uid 10001, and `make egress-check` proves it has no route out.

## Kill criterion (if Experimental)
n/a (Proposed).

## History
- 2026-12-13: proposed; stack chosen by the owner (#41).
