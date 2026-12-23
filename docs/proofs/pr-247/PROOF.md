# Proof of work: PR #247 (closes #243)

| Field | Value |
|---|---|
| PR | #247 P03 ADR-0014: set the Ollama context size on agent requests |
| Issue | #243 |
| Reviewed SHA | `5363adf990d82f237dea76f8fa886ddf66402356` |
| Merge base | `f9620628dbf833e407a520cd1813766cc4f2beaa` |
| Date (UTC) | 2026-12-23 (review session) |
| Toolchain | go1.27.5 darwin/arm64; host Python 3.15.3; agents venv Python 3.14.11; Docker 29.10.2 |
| Strands / ollama | strands-agents 1.70.0, ollama 0.6.5 (review venv and the local `agent-upgrader` image) |

P13 memory: the nightly brief is stale, so `docs/diary/lessons.md` was read. Applied lessons: database skips in unit
runs must be covered by `test-pg`; use a dedicated review Postgres port; collect Go counts with a separate JSON run.

Route (ADR-0025): ordinary PR. No Work Order targets this repo (all local orders target `tmorais/factory-sandbox`),
the branch and title carry no order ID, and the PR closes only #243.

## Commands

Logs are trimmed to the last 300 lines (all four are shorter) with the exit status appended.

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | venv created | not timed |
| `make lint` | 0 | clean | 2s |
| `make test` | 0 | Go packages ok; Python 256 passed, 0 skipped | 39s |
| `make test-e2e` | 0 | package ok | 13s |
| `make test-pg` (`rv-pg-247`, port 55247) | 0 | 112 pass lines, 0 FAIL, 0 SKIP | 4s |
| `go test -count=1 -json ./...` | 0 | 897 test passes, 0 failures, 42 database skips; all 42 pass in `test-pg` | not timed |
| `pytest -rs --junitxml` | 0 | 256 passed, 0 skipped | 17s |
| `pytest -v tests/test_ollama_context.py` | 0 | 16 passed, 0 skipped | 2s |
| `go test -v ./deploy/local -run 'ContextSize\|SelfProfile'` | 0 | all pass, 0 skipped | 1s |
| New tests against `main`'s `models.py` | 1 (expected) | 10 failed, 6 passed; file restored after | 2s |

The four suites ran at the same time; none failed, so nothing was rerun.

## Spec trace (`docs/specs/243-ollama-context-size.md`)

| Scenario | Given / When / Then | Test | File:line | Result |
|---|---|---|---|---|
| S243-1 | ollama, no setting / request sent / `num_ctx=16384`, `num_predict=8192` | `test_chat_request_carries_context_and_output_limits[env0]` | `agents/tests/test_ollama_context.py:50` | pass |
| S243-2 | larger value / request sent / `num_ctx` is that value | same test, `[env1]`, `[env2]` | `agents/tests/test_ollama_context.py:51` | pass |
| S243-3 | non-integer or not above the output limit / config read / `ModelConfigError` names the variable | `test_bad_context_size_is_rejected_for_ollama` (7 cases) | `agents/tests/test_ollama_context.py` | pass |
| S243-4 | anthropic or bedrock, bad or small value / config read / same config as without it | `test_hosted_providers_ignore_the_context_size` (6 cases) | `agents/tests/test_ollama_context.py` | pass |
| S243-5 | Compose with and without overlay / rendered / `agent-upgrader` has 16384 or the env-file value | `TestAgentContextSizeReachesTheContainer`, `TestSelfProfileRendersEligibleStack` | `deploy/local/self_profile_test.go:152`, `:82` | pass |

## Focus checks

- **Request:** Strands 1.70.0 `OllamaModel.format_request` spreads `options` and then adds `num_predict` from
  `max_tokens`, so both reach `/api/chat`. The stub-server test asserts the exact `options` object.
- **Hosted providers:** the variable is read only when the provider is `ollama`; `AnthropicModel` and
  `BedrockModel` arguments are unchanged.
- **Empty value:** Compose uses `:-`, so an empty value becomes 16384. A directly set empty process variable raises
  `ModelConfigError`, which S243-3 covers.
- **Containers:** `agent-upgrader` is the only service that runs the Ollama writer. The overlay changes its build
  target, image and toolchain mounts, and the rendered test shows the variable survives. `frontier` is fixed to
  `anthropic` and does not need it.

## CI on the reviewed SHA

`go`, `agents`, `images`, `egress`, `compose-demo`:
https://github.com/tmorais/software-factory/actions/runs/51204782272 (all success).
`work-item`: https://github.com/tmorais/software-factory/actions/runs/51204782245 (success).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #243; project item has P03, ADR-0014, step, matching Spec; no `docs/proofs/` change before this commit |
| 2 CI | pass | six checks green on the reviewed SHA |
| 3 Scope | pass | 10 files: setting, Compose pass-through, tests, spec, docs and env examples |
| 4 Invariants | pass | no contract, charter, kill-switch, budget, workflow, policy or test-weakening change; no credentials or AWS imports |
| 5 Decision hygiene | pass | Ollama and Strands already decided (ADR-0014); no new technology |
| 6 Suite | pass | table above |
| 7 Spec match | pass | S243-1 to S243-5 tagged, asserted and passing |
| 8 Hygiene | pass | secret pattern search of the diff is empty; no binaries; commit cites P03 and ADR-0014 |

Escalation: none. A local Compose environment variable is not deploy access or a credential, and no guardrail file
changes. The owner approval for 16,384 tokens is recorded on
https://github.com/tmorais/software-factory/issues/243#issuecomment-7972722581.

## Not run, and limits

- No live Ollama or model call (assignment: do not load a model). The fix is proven at the request level; the
  coordinator checks the live context size after the rebuild.
- `scripts/test-verify-agent-image.sh` was not run (only its environment list changed; not a gate-6 command).
- No local Compose stack was built or started; CI `compose-demo` is green.
- `agents/pyproject.toml` allows `strands-agents>=1.69` with no lockfile; the request shape was checked on 1.70.0.
