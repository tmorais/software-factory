# Proof: PR #331, self-hosted orders built by Claude Sonnet 5.6 (closes #324)

- Reviewed head: `8d2f12f587bb14b0fcbabbad9b004fdf9de7dccc`
- Merge base: `d4fe67e68008d6442880c22bf60daec172e961e3` (main)
- Date (UTC): 2026-12-29
- Tools: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Route (ADR-0025): ordinary PR. 17 local Work Orders, none for this repository, PR or branch. Closes only #324.

## Commands on the reviewed head

| Command | Exit | Result | Seconds |
|---|---|---|---|
| `make lint` | 0 | clean | 3 |
| `make test GO_TEST_FLAGS="-count=1 -v"` | 0 | Go 1307 pass, 0 fail, 48 skips (no Postgres DSN, all pass in `test-pg`); pytest 532 passed | 91 |
| `make test-e2e` | 0 | pass | 15 |
| `make test-pg GO_TEST_FLAGS="-count=1 -v"` (own `rv-pg-331`) | 0 | 141 pass, 0 fail, 0 skip | 3 |
| `go test -tags compose -count=1 -v -run 'Restart$' .` in `test/e2e` | 0 | 5 pass, 0 fail | 36 |
| `make test-agent-isolation` (project `rv331-iso`, fake upstreams) | 0 | 12 PASS lines, 0 FAIL | 136 |
| `make test-verify-agent-image` (own image tags) | 0 | pass | 215 |
| `scripts/egress-check.sh`, anthropic and ollama | 0, 0 | all checks passed; `EGRESS_CHECK_SKIP_MODEL=1` | n/a |
| Replay of histories recorded on `d4fe67e` | 0 | 2 of 2 replay on the head | n/a |

CI on the reviewed head was green, `compose-demo` and `egress` included.

The first egress run of both providers exited 1: the reviewer's env file left real adapters on with no GitHub
credential, so `factoryd` restarted in a loop. The reruns set `FACTORY_AGENT=fake`, as CI does, and passed.
Both runs used disposable projects with their own images, ports and subnets. No live model call was made.

Replay: two self-target histories were recorded on `d4fe67e` with fake adapters, one with an unknown-cost
failure and a successful retry, one with two such failures. Both replay without a nondeterminism error
(`replay-d4fe67e.log`). The temporary generator and replay tests were not committed.

## Spec trace

| Scenario | Then (short) | Tests | Result |
|---|---|---|---|
| S324-1 | pinned model, gateway and v3 queue checked at admission and execution | `internal/api/api_test.go:185`, `internal/agenthttp/self_runtime_test.go:20` | pass |
| S324-2 | stops before another call; only a verified tree is delivered | `agents/tests/test_run_limits.py:60`, `internal/agenthttp/self_runtime_test.go:21` | pass |
| S324-3 | unknown spend reserves the balance and halts | `internal/playbook/failed_attempt_test.go:199` | pass |
| S324-4 | ordinary and evaluation behavior kept | `failed_attempt_test.go:164`, `runner_test.go:525`, `test_run_limits.py:134`, `test_golden_tasks.py:287` | pass |
| S324-5 | gateway requires the stack token; verify commands do not get it | `scripts/test-agent-isolation.sh:253` | pass |
| S324-6 | incomplete usage is reported as a lower bound | `failed_attempt_test.go:200`, `self_runtime_test.go:78`, `test_run_limits.py:145` | pass |
| S159-1 / S109-4 | only provider, model and endpoint as pinned; no fallback | `internal/selfruntime/selfruntime_test.go:29`, `cmd/factoryd/self_profile_test.go:30`, `deploy/local/self_profile_test.go:63`, `internal/api/worker_admission_test.go:68`, `agents/tests/test_self_profile.py:24` | pass |
| S159-2 to S159-4 | cap, turn, verify and deadline stops | `agents/tests/test_run_limits.py`, `internal/agenthttp/runner_test.go` | pass |
| S159-5 | reserve and halt; old histories replay | `internal/playbook/failed_attempt_test.go:201`, replay above | pass |
| S298-2, S298-16 | key absent from the agent; only the exact token is served | `scripts/test-agent-isolation.sh:163,252` | pass |
| S298-17 | verify command gets 403 and finds the token nowhere | `scripts/test-agent-isolation.sh:254` | pass; see note |

Note on S298-17: the probe asserts over every process it can read, init included. It does not separately assert
that the health check was running at that instant.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #324; `Spec:` line and project Spec field agree |
| 2 CI | pass | green on the reviewed head and on `d4fe67e` |
| 3 Scope | pass | changes follow #324, spec 324 and the owner's approvals |
| 4 Invariants | pass | no change to `charter.go`, `policies/`, contracts or kill switch; new workflow branch is versioned |
| 5 Decision hygiene | pass | ADR-0025 and ADR-0031 updated; decision log regenerates with no diff |
| 6 Tests | pass | table above |
| 7 Spec match | pass | table above |
| 8 Hygiene | pass | no secrets or binaries in the diff; the owner approved a one-time exception for existing commit messages |
| 9 Security (ADR-0027) | pass | dispatch `ctx_d791d15da31d`, head `8d2f12f`, verdict pass; findings on earlier heads closed. A second pass on the same head: `ctx_b2939df84404` |

Gate 9 counts: the passing report lists 2 low findings, neither blocking. Clean checkout: not verifiable.

Owner approvals on #324: model switch
([comment](https://github.com/tmorais/software-factory/issues/324#issuecomment-8164325656)); further review rounds,
gateway token sharing, self-hosting-only limits and the commit-message exception
([comment](https://github.com/tmorais/software-factory/issues/324#issuecomment-8168151220)).

## Rollout

Drain v2 self-hosting workers before moving to the v3 queue; keep a v2 poller until existing v2 runs finish.
