# Proof of work: PR #103 (issue #99, spec 99)

- Reviewed SHA: f1874a07bcd0703c56e8720a6cd5bc6d33d35cb7 (branch p10/99-demo-live-console, updated onto main 0487532)
- Merge base: 04875322aee9e59ebe74bf6b0aa39dc4350ebce4
- Date (UTC): 2026-12-18
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3 (agents venv), Docker 29.10.2
- Logs are trimmed to the final 300 lines (plus FAIL/SKIP/panic lines).

## Commands

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok, 116 Python passed |
| make test-e2e | 0 | pass |
| make test-console | 0 | 60 pass, 0 fail |
| make test-pg (rv-pg-103, port 55103) | 0 | pass |
| live demo run (`console-demo.sh start`, submit, SSE, restart, SIGTERM) | n/a | see below |

## Spec trace

| Scenario | Summary | Test | File | Result |
|---|---|---|---|---|
| S99-1 | plan lists v1 Console on 127.0.0.1:18088 | TestPlanListsLoopbackV1Console | scripts/console_demo_test.go:275 | pass |
| S99-2 | caddyfile = shipped file with only upstream replaced | TestConsoleCaddyfileOnlyChangesUpstream | scripts/console_demo_test.go:284 | pass |
| S99-3 | busy 18088 is a startup error | TestStartRefusesBusyConsolePort | scripts/console_demo_test.go:297 | pass (not skipped) |
| S99-4 | live: orders appear, write refused, shared fleet unchanged, cleanup | live run (reviewer) | n/a | pass |
| S99-5 | SSE reconnect after Console restart | live run (reviewer, partial) | n/a | pass for API; no browser |

Live run (local worker, fake adapters, no inference): demo Console on 18088 served /v1/stats and /v1/workorders for the
demo stack; POST through it returned 405; a 3rd order wo-2026-980003 submitted while /v1/events was open emitted an SSE
`status` event (landed) and appeared on 18088 but not on the shared 8088 (which stayed at 2 orders); after
`docker restart` of the Console container /v1/stats returned 200; SIGTERM of `start` left no demo container, image tag,
or listener. No browser was available, so S99-4/S99-5 UI rendering (status chip text) was not observed; SSE and API were.

## CI on reviewed SHA
agents, compose-demo, egress, go, images: pass (run 50307440249); work-item: pass (run 50307440088).
https://github.com/tmorais/software-factory/actions/runs/50307440249

## Gates
1. Base/link: pass. Base main, Closes #99, project item has Pillar P10, ADR-0015, Step local-14, Spec set.
2. CI: pass. All checks green on the reviewed SHA.
3. Scope: pass. 3 files: spec, console-demo.sh, its test.
4. Invariants: pass. No contract, charter, workflow, policy, credential or AWS change; read-only proxy preserved.
5. Decision hygiene: pass. No new technology; decision log untouched.
6. Full suite: pass. See table.
7. Spec match: pass. S99-1..3 tested; S99-4/5 are live scenarios declared as such in the spec.
8. Hygiene: pass. No secrets.
