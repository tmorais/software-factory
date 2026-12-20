# Proof of work: PR #175 (closes #174)

- PR: https://github.com/tmorais/software-factory/pull/175 "P12: Cut subagent startup tokens with scoped implementer agent"
- Issue: #174 (P12, ADR-0002, ADR-0022). Spec: exempt (agent harness configuration and docs, ADR-0024)
- Reviewed SHA: 8a054318dc288aaf5a55743f733362bff3565004
- Merge base: 94c3583588e5b75d2f67276127c79320f89ac2b5
- Date (UTC): 2026-12-20
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Logs are trimmed to the last 300 lines plus every FAIL/SKIP/panic line.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go: all packages ok (503 test passes, 28 skips = Postgres tests without PG_DSN, covered by make test-pg); pytest 133 passed |
| go test -count=1 -json ./... | 0 | counts above |
| make test-e2e | 0 | ok, real in-process Temporal |
| make test-pg (rv-pg-175, port 55175) | 0 | 68 PASS lines, TestPostgresStoreContract ran, 0 skip |

## Spec trace
exempt: agent harness configuration and docs; no product behaviour or Go/Python code changed. Verified behaviours:
- .claude/settings.json is valid JSON with `disableClaudeAiConnectors: true` (lint and unit suites green; no code reads it).
- implementer.md carries the P13 check, codegraph init, spec-first, lint/test, PR-body and never-merge rules moved from CLAUDE.md; tools allowlist has no Skill/Agent/web tools.
- Not verified: the issue's acceptance for a subagent transcript (no `deferred_tools_delta` or `skill_listing`) was not run; the PR measured a top-level `claude -p --agent implementer` session (13,475 vs 29,467 first-call tokens). The owner approved the PR after the escalation disclosed this proxy.

## CI on reviewed SHA
All green: images, go, agents, compose-demo, egress (run https://github.com/tmorais/software-factory/actions/runs/50631282426), work-item (https://github.com/tmorais/software-factory/actions/runs/50631282483).

## Gates
1. Base/link: pass. Base main, closes #174 only, on project with P12, ADR-0002/0022, step set; Spec exempt in body and project field; no docs/proofs change by PR.
2. CI: pass, all checks green on SHA.
3. Scope: pass. 4 files, all within issue items 1-4.
4. Invariants: pass. No code, contract, charter, policy or workflow changes; no credentials.
5. Decision hygiene: pass. No new technology; decision-log untouched.
6. Local suite: pass (table above), plus compose-demo green in CI.
7. Spec match: exempt (config/docs), reason stated in issue and PR.
8. Hygiene: pass. No secrets; commit cites P12, ADR-0002, ADR-0022.
Guardrail escalation: owner replied "approved" under the needs-human comment (2026-12-20T13:30:02Z), after the head commit (13:28:16Z); head unchanged since.
