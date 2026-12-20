# Proof of work: PR #178 (closes #176)

- PR: #178 (instructions only; spec `exempt: agent instructions only`)
- Reviewed SHA: fbc6bf4c25d7aa2e0c5f416898441c693400e6e0; merge base e24454bdc67ce10c33eeb4f09d9cf3f0a1635aa4
- Date (UTC): 2026-12-20; review round 3
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Owner decision: issue #176 "Owner decision (2026-12-20)" authorizing round 3 and a reduction below 25%; `approved` on PR #178 at 14:41:08Z, directly after the Needs human decision question for head fbc6bf4 (14:37:46Z). Head unchanged since.

## Commands
| Command | Exit | Result |
|---|---|---|
| `make lint` | 0 | pass |
| `make test` (after `make setup-agents`) | 0 | Go packages ok; Python 133 passed |
| `make test-e2e` | 0 | ok (real in-process Temporal) |
| `make test-pg` (throwaway `rv-pg-178`, stopped after) | 0 | pass, 0 FAIL, 0 SKIP |

Logs are trimmed to the final 300 lines plus every FAIL/SKIP/panic line. The first `make test` run failed only because `agents/.venv` was missing; the rerun after `make setup-agents` passed.
Not run: Ollama inference tests (no agent or model code changed).

## CI on reviewed SHA
agents, compose-demo, egress, go, images and work-item: pass.

## Audit
- `AGENTS.md` differs from main only in the P13 step 1 "outdated" definition (`git diff --quiet <source commit> <task base> -- docs/proofs docs/diary`), which matches the brief's inputs.
- `.claude/agents/pr-reviewer.md`: frontmatter lines 1-7 identical to main (including `mcp__caveman__caveman_retrieve`); gate 4 keeps the explicit invariant list including "No credentials"; the escalation exception keeps "body or comments"; owner-decision rules, proof chain and regex preserved. No drift found in round 3.
- No other file differs from main.

## Gate checklist
1. Base/link: pass (base main, Closes #176, Spec exempt line)
2. CI: pass
3. Scope: pass
4. Invariants: pass (no code changed; guardrail text preserved)
5. Decision hygiene: pass (no new technology)
6. Local suite: pass (above)
7. Spec: exempt, instructions only
8. Hygiene: pass

Spec trace: exempt: agent instructions only. Verified behaviours: reviewer prompt meaning preserved; P13 command correct.
