# Proof of work: PR #58 (closes #41, sub-issue of #36)

| Field | Value |
|---|---|
| PR | #58 ADR-0023: Console v1 web app (TypeScript web components, Caddy) |
| Issue | #41 |
| Reviewed SHA | 414a6988bf0a672db09edb6e27f5947396f5524c |
| Verdict at this SHA | needs-human (ci.yml guardrail change not covered by a recorded owner decision); one non-blocking-for-owner finding, see below |
| Toolchain | go1.27.5 darwin/arm64; Python 3.14 (agents venv); Node v26.10.0 (CI uses 24); Docker 29.8.1 |
| Reviewer | pr-reviewer agent, detached worktree at the reviewed SHA |

Logs are trimmed: final 300 lines plus every FAIL, SKIP or panic line (none occurred). Raw logs stay local (gitignored `.proofs/`).

## Commands
| Command | Exit | Result | Log |
|---|---|---|---|
| `make lint` | 0 | pass | lint.log |
| `make test` (Go + Python) | 0 | pass: 15 Go packages ok, Python 77 passed | unit.log |
| `make test-console` | 0 | 36 passed, 0 fail, 0 skipped (strict tsc + node:test) | console.log |
| `make test-e2e` | 0 | pass | e2e.log |
| `make test-pg` (throwaway postgres, port 55458) | 0 | pass: 0 FAIL, 0 SKIP | pg.log |
| decision-log regenerate | 0 | no diff vs committed file | n/a |
| `docker build -f deploy/docker/console.Dockerfile .` | 0 | 69.8 MB | console-build.log |
| `make up-app` (own compose project) then `EGRESS_CHECK_SKIP_MODEL=1 make egress-check` | 0 | all console checks PASS: no route to 1.1.1.1, 93.184.216.34, api.github.com; cannot resolve example.com or any peer except factoryd; no proxy; uid 10001; read-only rootfs; GET /v1/system 200; POST /v1 405; published 127.0.0.1:8088 only via host-edge | egress.log |
| curl 127.0.0.1:8088 | n/a | `/`, `/js/main.js`, `/healthz`, `/v1/system` 200 with strict CSP; POST and PUT on /v1 405; container user 10001, read-only, cap_drop ALL, no-new-privileges, only on console-net | curl.log |

## Spec trace (docs/specs/41-console-webapp.md)
All tests in console/test/*.test.mjs passed in the run above (36/36). S41-9 and S41-10 are also proven by the egress job (CI and local run).

| Scenario | Test(s) | Result |
|---|---|---|
| S41-1 | api: "list requests /v1/workorders and maps the page"; views: "fleet renders one row per Work Order with a deep link", "fleet says when run status is unavailable" | pass |
| S41-2 | router: "fleet query keeps only known, non-empty keys...", "submitting the filter form drops the cursor..."; api: "list passes filters and returns next_cursor"; views: filters/Older link, no Older link/Newest link, unknown filter value | pass |
| S41-3 | api: "get and timeline use encoded ids"; views: record+timeline in order, empty timeline explains why, record without live run state | pass |
| S41-4 | api: "system maps kill switch and components"; views: "system shows kill switch and health" | pass |
| S41-5 | router: "routes parse from hashes", "link then parse is the identity...", "every route view has a custom element tag" | pass |
| S41-6 | api: errors carry status, network failure/wrong shape; views: error states with retry, rejected filter keeps form, empty states differ | pass |
| S41-7 | security: hostile values become text nodes, hostile repo never a link, node builder refuses dangerous tags/attrs, no HTML sink in source | pass |
| S41-8 | api: same-origin /v1 only; security: no other origin, index.html same-origin assets; static: Caddyfile CSP and GET/HEAD-only proxy, ADR-0023 fitness function; curl.log | pass |
| S41-9 | static: Caddyfile suits read-only non-root; egress.log (uid, read-only, no egress, no proxy); curl.log (inspect flags) | pass |
| S41-10 | egress.log: "published by host-edge on 127.0.0.1:8088 only", "publishes no port itself" | pass |
| S41-11 | static: index.html lang/title/skip link/landmarks; stylesheet focus visible; views: captions, th scope, labels, text status | pass |

## CI on the reviewed SHA
All five jobs passed: agents, compose-demo, egress, go, images (see `gh pr checks 58`; run 49147358146).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, closes #41, on project (In Review); Pillar P10, ADR-0023, Step local-14 set |
| 2 CI | pass | all checks green |
| 3 Scope | pass | console, ADR, spec, compose, egress check, docs only |
| 4 Invariants | pass | no Go/charter/kill-switch/budget change; no AWS imports; no credentials |
| 5 Decision hygiene | pass | ADR-0023 present with door and fitness function; decision-log matches script |
| 6 Verification | pass | rerun by reviewer, see above |
| 7 Hygiene | pass | commits cite ADR-0023 / spec IDs; no secrets |
| Guardrail | ESCALATE | `.github/workflows/ci.yml` changed; the #41 owner comment records the stack only, not workflow changes |

## Findings
- `deploy/docker/console.Dockerfile:3` `FROM node:24-alpine` and `alpine:3.25` are floating tags, not digest or patch pinned (Caddy is digest-pinned). Other images in the repo pin patch versions. Requested: pin the Node image (tag with patch, ideally digest).
