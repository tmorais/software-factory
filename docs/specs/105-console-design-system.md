# Spec 105: Console v1 adopts the Em Producao design system

| Field | Value |
|---|---|
| Issue | #105 (Console v1, #36) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023 |
| Status | Implemented |

## Problem
The Console used its own ad hoc palette and `system-ui`. The Em Producao design system (`design/em-producao`) defines
the tokens, fonts and the noite/papel themes.

## Scope
- **In:** `console/public/tokens.css` (generated), `theme-bridge.css`, self-hosted `fonts/`, `index.html` links,
  `style.css` (drops its own palette and font), tests.
- **Out:** `console/src` (no JS change), Caddyfile and CSP (unchanged: everything is same-origin), any API.

## Contract
- `tokens.css` is the exact output of `design/em-producao/tokens_to_css.py`; never edited by hand.
- Load order: `tokens.css`, `theme-bridge.css`, `style.css`. The bridge maps the Console variables (`--bg`, `--fg`,
  `--link`, ...) to tokens; `style.css` must not redefine them.
- Theme follows the OS (`prefers-color-scheme`); `data-theme="noite|papel"` overrides it.
- Fonts are woff2 files served from `/fonts/` (CSP `font-src 'self'`).

## Scenarios

### S105-1: tokens.css is generated
- **Given** `tokens.json` and `tokens.status.json` **When** the generator runs **Then** its output equals `tokens.css`.
- **Test level:** unit

### S105-2: AA contrast in both themes
- **Given** `tokens.css` **When** `contrast_check.py` runs **Then** every text/background pair is >= 4.5:1.
- **Test level:** unit

### S105-3: Stylesheet order
- **Given** `index.html` **Then** tokens, bridge and `style.css` load in that order.
- **Test level:** unit

### S105-4: Same-origin fonts
- **Given** `tokens.css` **Then** every `url()` is `fonts/<name>.woff2`.
- **Test level:** unit

### S105-5: Tokens are not overridden
- **Given** `style.css` **Then** it defines no palette variables or colour-scheme media query and uses `--font-body`.
- **Test level:** unit
- **Browser check (demo Console, both themes):** body is Archivo on `#F3F0E8`/`#0D0F12`, Archivo loads, no CSP errors.
