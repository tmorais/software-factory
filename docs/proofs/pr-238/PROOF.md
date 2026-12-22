# Proof of work: PR #238 (round 2)

**Verdict: changes requested.** Gate 7 (S237-3) fails. This file replaces the round-1 proof; every result below is from `9c6ff7c`.

- PR #238, issue #237, reviewed SHA `9c6ff7c1e159fb54f8869467cb4490f4cfce90cd`, merge base `1d7f7a9816ced86335ecd26c729b63e3c78a8fde`
- Date 2026-12-22 (UTC). go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2, git 2.98.0 (2.47.3 in `golang:1.26.12-trixie`)
- Route: ordinary PR. The only Work Order targets factory-sandbox and failed.
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Commands

| Command | Exit | Result | Seconds |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | pass | 2 |
| `make test` | 0 | pass, 232 Python tests | 37 |
| `make test-e2e` | 0 | pass | 13 |
| `make test-pg` (own `rv-pg-238`, stopped after) | 0 | 112 passed, 0 failed, 0 skipped | 4 |
| `go test -count=1 -json ./...` | 0 | 874 passed, 0 failed, 42 skipped (30 pgstore, 11 pgaudit, 1 lander: database cases, run by test-pg) | |
| same in `test/e2e` | 0 | 4 passed | |
| `pytest -q --junitxml` in `agents` | 0 | 232 passed | |
| `go test -race` forge, agenthttp, cicontainer | 0 | pass | |
| those three packages with hostile proxy variables | 0 | pass | |
| `go test -run Proxy ./internal/forge`, git 2.47.3, no network | 0 | pass | |
| PR's new tests against `git.go` from `3e10831` | 1 (expected) | all 10 credential cases fail | |
| env passthrough removed | 1 (expected) | 3 proxy tests fail | |

## Blocking finding

`proxyHasCredentials` looks for a literal `@`. git also accepts `%40` as the separator between credentials and host:
it decodes it, so the value is a proxy URL with credentials, but git's stderr is not withheld.
When the rest of the value does not parse, git prints the decoded user name and password.
Real `git fetch`, `HTTPS_PROXY` and `https_proxy`, same result on git 2.98.0 and 2.47.3:

| Value (USER = bob, PW = s3cretpw) | git prints in the error |
|---|---|
| `http://USER:PW%40proxy.invalid:99999` | `Unsupported proxy syntax in 'USER:PW(at)proxy.invalid:99999'` |
| `http://USER:PW%40proxy.invalid:bad` | the same, with `:bad` |
| `http://USER:PW%40[bad` | `Unsupported proxy syntax in 'USER:PW(at)[bad'` |

`(at)` stands for the `@` git printed. With a valid host and port the same separator works as credentials and the
errors seen (407, 403) did not print them. Some other `%40` shapes printed the value still encoded (path, unsupported
scheme). This needs a mistyped proxy URL; the compose proxy URLs carry no credentials.

## Other probes

- Every round-1 leaking case, and the malformed `@` cases, now return only the exit status and the withheld message,
  through both `Run` and `StagedPatch`. The wrapped `ExitError` carries no stderr.
- A value with no separator at all (`http://bob:s3cretpw`) is echoed by git. It is a malformed host and port, not
  userinfo, so it is not counted against the PR.
- Round 1 said the `github.go` follow-up did not reproduce. That was wrong: it does, and it is filed as #239.
  The PR body still says it did not reproduce.

## Spec trace

| Scenario | Given / When / Then | Test | file:line | Result |
|---|---|---|---|---|
| S237-1 | proxy stub / fetch with token / CONNECT, no Authorization | `TestGitFetchGoesThroughProxy` | `internal/forge/proxy_test.go:57` | pass |
| S237-2 | none or all six set / env built / clean env plus those set | `TestGitEnvPassesOnlyProxyVariables` | `internal/forge/proxy_test.go:75` | pass |
| S237-3 | credentialed or malformed proxy URL / git fails / only the withheld message | `TestGitErrorWithheldWhenProxyHasCredentials`, `TestGitErrorKeepsStderrWithoutProxyCredentials` | `internal/forge/proxy_test.go:105`, `:132` | tests pass; **not met** for the `%40` cases |

## CI on the reviewed SHA

agents, egress, go, images, compose-demo: pass (https://github.com/tmorais/software-factory/actions/runs/51041062791).
work-item: pass (https://github.com/tmorais/software-factory/actions/runs/51041067763).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`, closes #237, Pillar/ADR/Step/Spec set; only reviewer proof under `docs/proofs/` |
| 2 CI | pass | all checks green on `9c6ff7c` |
| 3 Scope | pass | spec, `git.go`, `proxy_test.go` |
| 4 Invariants | pass | no workflow, charter, kill switch, budget or AWS change; no credentials added |
| 5 Decision hygiene | pass | no new technology |
| 6 Suite | pass | table above |
| 7 Spec match | **fail** | the issue requires that proxy credentials never appear in errors; `%40` cases print them |
| 8 Hygiene | pass | no secrets or binaries; PR commits cite P03 / ADR-0020 |

## Not covered

A live fetch or push through the real Squid proxy.
