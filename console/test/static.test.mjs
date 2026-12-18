import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync("public/index.html", "utf8");
const css = readFileSync("public/style.css", "utf8");
const caddy = readFileSync("../deploy/docker/console/Caddyfile", "utf8");
const pkg = JSON.parse(readFileSync("package.json", "utf8"));

// spec: S41-11
test("index.html has lang, title, skip link, landmarks and a viewport", () => {
  assert.match(html, /<html lang="en">/);
  assert.match(html, /<title>[^<]+<\/title>/);
  assert.match(html, /<a class="skip" href="#main">/);
  for (const t of ["<header>", '<nav aria-label="Primary">', '<main id="main" tabindex="-1">']) assert.ok(html.includes(t), t);
  assert.match(html, /name="viewport"/);
});

// spec: S41-11
test("the stylesheet keeps focus visible and the tokens respect the OS colour scheme", () => {
  assert.match(css, /:focus-visible/);
  assert.match(readFileSync("public/tokens.css", "utf8"), /prefers-color-scheme: light/);
  assert.doesNotMatch(css, /\*\s*{[^}]*outline:\s*none/);
});

// spec: S41-8
test("the Caddyfile sends a strict CSP, proxies only GET and HEAD of /v1, and serves static files", () => {
  const csp = caddy.match(/Content-Security-Policy\s+"([^"]+)"/)?.[1] ?? "";
  assert.match(csp, /default-src 'self'/);
  assert.doesNotMatch(csp, /unsafe-inline|unsafe-eval|https?:|\*/);
  for (const d of ["script-src 'self'", "style-src 'self'", "connect-src 'self'", "object-src 'none'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'none'"]) {
    assert.ok(csp.includes(d), d);
  }
  assert.match(caddy, /reverse_proxy\s+factoryd:8080/);
  assert.match(caddy, /not method GET HEAD/);
  assert.match(caddy, /respond[^\n]*405/);
  assert.match(caddy, /file_server/);
  assert.match(caddy, /X-Content-Type-Options\s+nosniff/);
});

// spec: S41-9
test("the Caddyfile suits a read-only, non-root container", () => {
  assert.match(caddy, /admin\s+off/);
  assert.match(caddy, /auto_https\s+off/);
  assert.match(caddy, /:8080/);
  assert.match(caddy, /\/healthz/);
});

// spec: S41-8
test("ADR-0023 fitness function: zero runtime dependencies, typescript pinned as the only devDependency", () => {
  assert.equal(pkg.dependencies, undefined);
  assert.deepEqual(Object.keys(pkg.devDependencies), ["typescript"]);
  assert.match(pkg.devDependencies.typescript, /^\d+\.\d+\.\d+$/);
});
