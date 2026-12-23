# PR #311 proof

Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

- PR: https://github.com/tmorais/software-factory/pull/311, issue #308
- Reviewed head: 4987f0b723e99e484a229e7b66595d5bedf53576; merge base and main: 63f86ddf644c398c06ce7522370779d423d28be1
- Date (UTC): 2026-12-23T23:12Z
- go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | ok | not timed |
| make lint | 0 | pass | 2s |
| make test | 0 | pass | 70s |
| go test -count=1 -json ./... | 0 | 990 pass, 42 skip (database; all pass in test-pg), 0 fail | not timed |
| pytest -q --junitxml (agents) | 0 | 394 passed | 40s |
| make test-e2e | 0 | pass | 15s |
| make test-pg (rv-pg-311, port 55311, stopped) | 0 | 112 pass, 0 skip, 0 fail | 5s |
| go test -race -count=5 ./internal/cicontainer ./internal/forge | 0 | pass | 97s / 12s |
| IMAGE=rv-311-agent-selfhost:test BASE_IMAGE=rv-311-agent:test make test-verify-agent-image | 0 | PASS S230-1..4; both tags removed | 188s |

## Spec trace (docs/specs/230)
| ID | Then (short) | Tests | Result |
|---|---|---|---|
| S230-1 | verify passes in self-hosting agent | scripts/test-verify-agent-image.sh:96, agents/tests/test_agent_selfhost.py:25 | pass |
| S230-2 | broken work fails | scripts/test-verify-agent-image.sh:101 | pass |
| S230-3 | still the agent | script:36, test_agent_selfhost.py:59 | pass |
| S230-4 | default agent unchanged | script:30, test_agent_selfhost.py:32, deploy/local/self_profile_test.go:121 | pass |
| S230-5 | only self-hosting profile selects it | deploy/local/self_profile_test.go:122 | pass |
| S230-6 | runs on main push, skipped on PR | internal/cicontainer/ci_test.go:289; main push part checked after merge | pass / pending merge |
| S230-7 | unreadable image fails | test_agent_selfhost.py:53, script:39 | pass |
| S230-8 | waits for every workflow run | internal/cicontainer/ci_test.go:319,372,388,412,437; runs_test.go:44,67,89,100 | pass. "workflow runs are not read" after a local failure was verified by reading ci.go only (no assertion) |
| S230-9 | red agent-image stops new orders | cmd/wocompile/main_test.go:89,112 | pass |
| S230-10 | only outdated PR runs cancelled | internal/archtest/ci_workflow_test.go:11 | pass |

## CI on the reviewed head
All required checks and security pass; agent-image skipped. https://github.com/tmorais/software-factory/actions/runs/51459613687

## Gates
1. pass: base main, closes only #308; project Pillar P06, ADR-0014, Step, Spec set.
2. pass: checks above.
3. pass: diff matches the issue.
4. pass: no invariant loosened, no assertion removed; ci.yml change covered by the approval on #308 (2026-12-23T20:28:42Z).
5. pass: no new technology; decision log untouched.
6. pass: table above.
7. pass: table above.
8. pass: no secrets or binaries; non-merge commits cite pillar and ADR IDs.
9. pass: ctx_a382e6c30b05 passed this head (critical 0, high 0, medium 0, low 2). The earlier block verdicts left low findings L1 (open) and L2 (closed for new orders only); the owner accepted both: https://github.com/tmorais/software-factory/pull/311#issuecomment-8013688680 (2026-12-23T23:56:00Z), under the question https://github.com/tmorais/software-factory/pull/311#issuecomment-8012514349.
   - Verified: dispatch succeeded, claude-sonnet-5-6, only dispatch on its terminal, definition loaded from origin/main, merge base matches.
   - Full diff: unrestricted Read of the 933-line diff file, later retrievals, worker statement. Orca clipped transcript outputs.
   - clean checkout: not verifiable. Workspace security-main HEAD and reflog do not show the reviewed head.
   - All runs: two earlier block verdicts (9fe0ded2, b8624f30), this pass.

Route: ordinary. Live factory listing: 17 Work Orders, all tmorais/factory-sandbox; none matches PR, branch, issue or head.
Third round: approved by the PR comment of 2026-12-23T22:34:27Z, on condition that every gate passes.
Rechecked before this commit: route, head, main, CI and gate 9 unchanged.
