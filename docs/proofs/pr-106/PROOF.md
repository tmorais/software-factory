# Proof of work: PR #106 (issue #105)

- Reviewed SHA: 0453bb578ce7938345a602104551f6e8f8501b2e; base main; date 2026-12-18 UTC
- Toolchain: go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd
- Logs trimmed to the last 300 lines plus FAIL/SKIP/panic lines. Full logs kept locally.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test (Go + 116 pytest) | 0 | pass, 0 FAIL |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-106, port 55106) | 0 | pass, 0 skip |
| cd console && npm test | 0 | 65 pass, 0 fail, 0 skipped |

## Spec trace (docs/specs/105-console-design-system.md)
| ID | Then | Test (console/test/design-tokens.test.mjs) | Result |
|---|---|---|---|
| S105-1 | generator output equals tokens.css | line 12 | pass |
| S105-2 | AA 4.5:1 both themes | line 18 | pass |
| S105-3 | tokens, bridge, style order | line 22 | pass |
| S105-4 | same-origin font urls | line 27 | pass |
| S105-5 | style.css defines no palette | line 32 | pass |

static.test.mjs S41-11 was retargeted (dark media query moved to tokens.css) and still asserts colour-scheme support.

## CI on reviewed SHA
Run 50312496933 (https://github.com/tmorais/software-factory/actions/runs/50312496933): agents, compose-demo, egress, go, images all pass. work-item pass (run 50312496731).

## Gates
1 pass (base main, Closes #105, project fields and Spec set); 2 pass; 3 pass (console/design/docs only); 4 pass (no invariant touched); 5 pass (no new ADR needed); 6 pass; 7 pass; 8 pass.
