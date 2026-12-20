# Proof of work: PR #179 (closes #177)

- Reviewed SHA: ae2549e51dbf0ef46b47c186022b0e65e5ea6c31; base main c307386; date 2026-12-20 (UTC)
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker version 29.10.2
- Logs trimmed to the final 300 lines plus FAIL/SKIP/panic lines.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test (Go + 133 Python) | 0 | pass (first run failed only on missing agents/.venv; `make setup-agents` then rerun green) |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-179, port 55179) | 0 | pass, 0 skips |

Spec trace: exempt: agent process rules only (docs/agent config; no behaviour). Verified the diff touches only AGENTS.md, CLAUDE.md and the `tools:` line of two agent files.

CI on head: go, agents, images, egress, compose-demo, work-item all SUCCESS.

| Gate | Result | Evidence |
|---|---|---|
| 1 Base/link | pass | base main; Closes #177; Spec exempt on PR and project item |
| 2 CI | pass | all 6 checks green |
| 3 Scope | pass | 4 files, as issue asks |
| 4 Invariants | pass | merge gates, escalations, merger and P13 unchanged; Orca-unavailable pauses; in-harness lookups keep no-inherited-history rule; caveman_retrieve is the only added tool |
| 5 Decision hygiene | pass | no new tech; decision-log untouched |
| 6 Tests | pass | table above |
| 7 Spec | pass | exempt |
| 8 Hygiene | pass | no secrets; commits cite P03/ADR-0022 |
| Owner decision | pass | "Owner decision (2026-12-20): approved" 14:22:07Z, after needs-human question for ae2549e at 14:21:05Z |
