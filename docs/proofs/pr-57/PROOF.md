# Proof of work: PR #57

- PR: #57, closes #42 (sub-issue of #36), spec `docs/specs/42-agent-runs.md`
- Reviewed SHA: 0f4ee10bf24301928f0e733e60058f49cf011f3f (round 3; PR head after merging main with #55; reviewed delta since cf9f3b1: queue and agent-runs routes, fields, wiring and docs both intact)
- Merge base: 19c8de5 (main)
- Date (UTC): 2026-12-14
- Toolchain: go1.27.5 darwin/arm64, Docker 29.8.1, Python 3.12 venv from `make setup-agents` (agents/.venv)

## Commands
| Command | Exit | Result | Log |
|---|---|---|---|
| `make lint` | 0 | pass | lint.log |
| `make test` (Go + pytest) | 0 | pass, 77 pytest tests | unit.log |
| `go test -race -count=5 ./internal/api` | 0 | pass | race.log |
| `make test-e2e` | 0 | pass | e2e.log |
| `make test-pg` (throwaway postgres:16, 127.0.0.1:55057, container rv-pg-57, removed after) | 0 | pass | pg.log |
| CI (`go`, `agents`, `egress`, `compose-demo`, `images`, `work-item`) | | checked on the merge head before merge | |

## Spec trace (internal/api/agentruns_test.go)
| Scenario | Summary | Test | Result |
|---|---|---|---|
| S42-1 | span invocations with model, tokens, tools, audit cost | TestAgentRunsReturnsInvocationsFromSpans, TestAgentRunsFallsBackToChatSpansForModelAndTokens (:120, :155) | PASS |
| S42-2 | prompts, tool args, file contents never returned | TestAgentRunsNeverReturnsContent (:175) | PASS |
| S42-3 | Jaeger off, 500, closed, bad JSON: degraded with reason, audit still filled | TestAgentRunsDegradesWithAReason (:188) | PASS |
| S42-4 | unknown Work Order: 404, Jaeger not queried | TestAgentRunsUnknownWorkOrderIs404 (:241) | PASS |
| S42-5 | limit 1..50, timeout, 8 MiB cap, truncation, tool name cap | TestAgentRunsLookupIsBounded (:248) | PASS |
| S42-6 | deep links from browser-facing UI URL | TestAgentRunsDeepLinksUseTheBrowserFacingURL (:327) | PASS |
| S42-7 | obs is internal, jaeger in NO_PROXY, no new port | TestComposeKeepsJaegerQueryOnAnInternalNetwork (:357) | PASS |

## Notes
- Redaction: only allow-listed tag keys are read (gen_ai.agent.name, model, usage tokens, tool name, error status); names are regex-checked; no tag or log is copied.
- Network: `obs` is `internal: true`, shared by factoryd and jaeger only; no new published port. Live `make egress-check` not run locally; CI `egress` job covers the app profile.
- Run of `make test` first failed in this environment only because `python` was not on PATH and no venv existed; rerun after `make setup-agents` passed. No log trimming.
- Egress (#60, bug #73): Jaeger and the Collector already had internet egress on main; this PR only adds the internal `obs` network (factoryd + jaeger), no new egress.
- Round 2: all commands rerun on cf9f3b1; S42-1..S42-7 pass.
- Round 3: all commands rerun on 0f4ee10; S42-1..S42-7 pass; decision log regenerates with no diff. pytest ran with the agents venv python (`python` not on PATH).
