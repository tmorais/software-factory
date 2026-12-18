# Proof of work: PR #101 (closes #100)

- Reviewed SHA: 3d7b4703d1d363ada42c69f2bb657b8606aa6788; base main 1d25bcd
- Date (UTC): 2026-12-18; go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd
- Logs are trimmed to the final 300 lines plus any FAIL/SKIP/panic lines.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test-go (Go unit) | 0 | pass |
| make test-agents (Python, after make setup-agents) | 0 | 116 passed |
| make test-e2e | 0 | pass |
| make test-pg (reviewer-pg.sh, container rv-pg-101, port 55101) | 0 | pass |
| make test-console | 0 | pass |

No inference tests apply; no model calls were made (Ollama not used, no cloud fallback).

## Spec trace
exempt: documentation-only testing instructions. The diff is 7 added lines in AGENTS.md (a "Testing rule" subsection under Commands). Verified: the referenced make target ollama-pull and default qwen3.8:27b exist in the Makefile. No code changed, so no scenario tests exist; the full suite above passed unchanged.

## CI on reviewed SHA (run 50304424641)
agents, compose-demo, egress, go, images: pass; work-item: pass (run 50304596665).

## Gates
1. Base/link: pass. Base main, Closes #100, project item has Pillar P09, ADR-0014, Step process, Spec exempt; PR Spec line matches.
2. CI: pass. All six checks green.
3. Scope: pass. Only AGENTS.md, +7 lines.
4. Invariants: pass. No code, contract, charter, policy, workflow touched.
5. Decision hygiene: pass. No new technology (restates ADR-0014); decision log untouched.
6. Local suite: pass (table above).
7. Spec match: pass, docs-only exemption stated in issue and PR.
8. Hygiene: pass. No secrets; commit cites P09/ADR-0014.

Guardrail scope: the change sits under Commands. It does not edit Work tracking, Review and merge, or Spec-driven sections, .claude/agents, workflows or templates, and it keeps the ADR-0022 automatic merge. It only adds requirements (run tests locally, disclose what did not run), so nothing is loosened. No escalation.
