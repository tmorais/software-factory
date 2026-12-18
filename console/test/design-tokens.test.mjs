// Guardas do design system no console. Spec: docs/specs/105-console-design-system.md
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, mkdtempSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";

const ds = "../design/em-producao";
const html = readFileSync("public/index.html", "utf8");

test("tokens.css is the exact output of tokens.json (no hand edits)", () => { // spec: S105-1
  const out = join(mkdtempSync(join(tmpdir(), "tok-")), "tokens.css");
  execFileSync("python3", ["-I", `${ds}/tokens_to_css.py`, `${ds}/tokens.json`, out, `${ds}/tokens.status.json`]);
  assert.equal(readFileSync("public/tokens.css", "utf8"), readFileSync(out, "utf8"));
});

test("every text/background pair in both themes meets WCAG AA 4.5:1", () => { // spec: S105-2
  execFileSync("python3", ["-I", `${ds}/contrast_check.py`, "public/tokens.css"]); // exit 1 fails the test
});

test("stylesheets load in order: tokens, bridge, console", () => { // spec: S105-3
  const at = (h) => html.indexOf(`href="${h}"`);
  assert.ok(at("/tokens.css") > -1 && at("/tokens.css") < at("/theme-bridge.css") && at("/theme-bridge.css") < at("/style.css"));
});

test("fonts and tokens use same-origin URLs only, as the CSP requires", () => { // spec: S105-4
  const css = readFileSync("public/tokens.css", "utf8");
  for (const [, u] of css.matchAll(/url\("([^"]+)"\)/g)) assert.match(u, /^fonts\/[a-z0-9-]+\.woff2$/);
});

test("style.css does not redefine the palette: the tokens own every colour and the font", () => { // spec: S105-5
  const css = readFileSync("public/style.css", "utf8");
  assert.doesNotMatch(css, /^\s*:root[^{]*{[^}]*--(bg|fg|muted|link|focus|ok|warn|bad|chip|line)\s*:/m);
  assert.doesNotMatch(css, /@media \(prefers-color-scheme/);
  assert.match(css, /font:[^;]*var\(--font-body\)/);
});
