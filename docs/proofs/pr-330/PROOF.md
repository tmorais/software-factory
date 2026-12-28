# Proof of work: PR #330 (closes #298)

| Field | Value |
|---|---|
| PR | #330, isolate the agent service in the local stack |
| Issue | #298 (Pillar P08, ADR-0014, Step agent-isolation) |
| Reviewed SHA | `b10a3ff81e5bd6695d1b7b6b8f67310813c19a7a` |
| Merge base | `5b5803df3ceb26b8ebdba25ed4383d59369131d8` (also `main` at review time) |
| Date (UTC) | 2026-12-28 |
| Toolchain | go 1.27.5 darwin/arm64; Python 3.15.3 (system `python3`); Docker 29.10.2 |
| Route (ADR-0025) | ordinary: 17 Work Orders in the local store, none refers to this repository, PR, branch or head |
| P13 memory | `.proofs/memory/patterns.md` was outdated, so `docs/diary/lessons.md`; applied: record each suite's exit status and take Go counts from `-json` |

Logs keep the last 300 lines plus every `FAIL`, `SKIP` or `panic` line. All tests are model-free with synthetic keys.

## Commands (reviewer's run at the reviewed SHA)
| Command | Exit | Result | Log |
|---|---|---|---|
| `make setup-agents` | 0 | venv created | |
| `make lint` | 0 | pass | `lint.log` |
| `make test` | 0 | 23 Go packages ok; 489 Python tests passed | `unit.log` |
| `go test -count=1 -json ./...` | 0 | 1285 passed, 0 failed, 48 skipped (Postgres, no DSN) | `unit-go.log` |
| `make test-e2e` | 0 | pass | `e2e.log` |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 7 passed, 0 skipped | `e2e-go.log` |
| `make test-pg` (own throwaway Postgres `rv-pg-9332`) | 0 | 3 packages ok | `pg.log` |
| `pytest -q -rs --junitxml` | 0 | 489 passed | `unit-py.log` |
| `make test-agent-isolation` | 0 | S298 container cases PASS | `agent-isolation.log` |
| `make test-console`, `make security`, `make test-verify-image` (own image tag) | 0 | pass | local only |

A first `make test-pg` run on an earlier head used a container another worker also used and then removed. It is
discarded; the run above used a container that stayed up and was stopped by this reviewer.

### Container checks on earlier heads
Runtime code is the same: after `bde33bfd` only documents, tests, the isolation script and one Compose comment changed.

| Check | Head | Result |
|---|---|---|
| `make test-verify-agent-image` (own image tags) | `bde33bfd` | exit 0 |
| `scripts/egress-check.sh`, provider `anthropic` (`EGRESS_CHECK_SKIP_MODEL=1`) | `f5bbad84` | exit 0, 107 PASS, 0 FAIL |
| `scripts/egress-check.sh`, provider `ollama` (`EGRESS_CHECK_SKIP_MODEL=1`) | `f5bbad84` | exit 0, 114 PASS, 0 FAIL |
| Plain Compose start, no token and no key | `f5bbad84` | healthy; `/invocations` 401 |
| Self-hosting overlay | `f5bbad84` | healthy; no Temporal port, `control` only; no token 401, right token reaches validation (400); placeholder in the agent |

Those Compose runs used an isolated copy under `/private/tmp` with their own project name, image tags, ports and subnets.

Not run by this reviewer: a real Anthropic or Ollama call; `EGRESS_CHECK_OTEL=1`; `make test-temporal-restart`,
`test-integration` and `test-intake`.

## Spec trace (docs/specs/298-agent-isolation.md)
| Scenario | Then | Test (file:line) | Result |
|---|---|---|---|
| S298-1 | streamed request passes gateway and proxy, incrementally | scripts/test-agent-isolation.sh:116 | pass |
| S298-2 | agent holds a placeholder, not the model key | deploy/local/agent_isolation_test.go:35; scripts/test-agent-isolation.sh:155 | pass |
| S298-3 | other paths, methods and providers get 403 | scripts/test-agent-isolation.sh:156, :248 | pass |
| S298-4 | incoming auth headers do not reach the upstream | deploy/local/agent_isolation_test.go:92; scripts/test-agent-isolation.sh:136 | pass |
| S298-5 | a failed upstream call logs no header or body | scripts/test-agent-isolation.sh:217 | pass |
| S298-6 | agent proxy allows no model host with `anthropic` | deploy/local/agent_isolation_test.go:36; scripts/test-agent-isolation.sh:157 | pass |
| S298-7 | with `ollama` only the listed calls pass | scripts/test-agent-isolation.sh:249 | pass |
| S298-8 | a verification command sees only allowlisted variables | agents/tests/test_agent_isolation.py:81; scripts/test-agent-isolation.sh:190 | pass |
| S298-9 | the service process is not readable by a command | scripts/test-agent-isolation.sh:191; scripts/test-verify-agent-image.sh:70 | pass |
| S298-10 | right token runs; missing or wrong token gets 401 | agents/tests/test_agent_isolation.py:37, :42; scripts/test-agent-isolation.sh:158 | pass |
| S298-11 | missing or malformed digest refuses; `/ping` open | agents/tests/test_agent_isolation.py:50, :57; scripts/test-agent-isolation.sh:232 | pass |
| S298-12 | factoryd sends the token; 401 is final, nothing spent | internal/agenthttp/token_test.go:14 | pass |
| S298-13 | `make` targets supply it; private file, removed by `down` | scripts/agent_token_test.go:15, :45, :52 | pass |
| S298-14 | no Temporal port or UI link when self-hosting | deploy/local/agent_isolation_test.go:75; internal/api/console_test.go:238; console/test/views.test.mjs:177 | pass |
| S298-15 | plain start is healthy and refuses invocations | deploy/local/agent_isolation_test.go:60; scripts/test-agent-isolation.sh:275 | pass |

## CI on the reviewed SHA
https://github.com/tmorais/software-factory/actions/runs/52394956306: agents, compose-demo, egress, go, images,
security pass; agent-image skipped by the workflow. work-item pass:
https://github.com/tmorais/software-factory/actions/runs/52394956359.
Base `main` CI: https://github.com/tmorais/software-factory/actions/runs/52389348366 (success).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #298, on the project with Pillar, ADR and Step; `Spec:` line matches the project field |
| 2 CI | pass | required checks green on the reviewed SHA |
| 3 Scope | pass | the issue's four controls, their tests and docs; two pipefail-safe fixes in required check scripts |
| 4 Invariants | pass | no charter, workflow, policy, budget or kill-switch change; one self-profile assertion now expects the placeholder instead of an empty key |
| 5 Decision hygiene | pass | ADR-0031 records the gateway with door type and fitness function; decision log matches the generator |
| 6 Local suite | pass | table above |
| 7 Spec match | pass | S298-1 to S298-15 traced above |
| 8 Hygiene | pass | no secrets or binaries in the diff; authored commits cite pillar or ADR IDs |
| 9 Security (ADR-0027) | pass | dispatch `ctx_447555badb67`, succeeded on claude-sonnet-5-6, head `b10a3ff8`, 0 findings |

Gate 9 checks: the worker loaded its definition from `origin/main`, saved the diff from the merge base to the full head,
read all of it and sent this verdict. First dispatch on its terminal; its workspace HEAD and reflog do not contain the
reviewed head. clean checkout: not verifiable.

Reviewer findings on earlier heads, all closed at this SHA: container case for S298-15; `make down` assertion for
S298-13; ADR-0031 pillar labels and wording; one outdated Compose comment.

## Owner approval
Required before merge: the `needs-human` question on #298 (new component and where the model key is held). Not given at
the time of this commit; the merge comment records it. The diff also adds a per-stack token for the agent endpoints
(issue scope: the agent accepts work only from the control plane), which that question does not name.
