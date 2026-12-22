# Proof of work: PR #238 (round 3)

**Verdict: all gates pass.** Every result below is from `4b9afe7`. Rounds 1 and 2 requested changes; their results are
history (see the PR comments).

- PR #238, issue #237, reviewed SHA `4b9afe71747d1b4f32460b1225ed75b6306aed93`, merge base `1d7f7a9816ced86335ecd26c729b63e3c78a8fde`
- Date 2026-12-22 (UTC). go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2, git 2.98.0 (2.47.3 in `golang:1.26.12-trixie`)
- Route: ordinary PR. The only Work Order targets factory-sandbox and failed.
- Third round: the owner's approval of option 1, https://github.com/tmorais/software-factory/pull/238#issuecomment-7949264327,
  answering https://github.com/tmorais/software-factory/pull/238#issuecomment-7948509012.
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Commands

| Command | Exit | Result | Seconds |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | pass | 1 |
| `make test` | 0 | pass, 232 Python tests | 35 |
| `make test-e2e` | 0 | pass | 10 |
| `make test-pg` (own `rv-pg-238`, stopped after) | 0 | 112 passed, 0 failed, 0 skipped | 2 |
| `go test -count=1 -json ./...` | 0 | 893 passed, 0 failed, 42 skipped (30 pgstore, 11 pgaudit, 1 lander: database cases, run by test-pg) | |
| same in `test/e2e` | 0 | 4 passed | |
| `pytest -q --junitxml` in `agents` | 0 | 232 passed | |
| `go test -race` forge, agenthttp, cicontainer | 0 | pass | |
| those three packages with hostile proxy variables | 0 | pass | |
| `go test -run 'Proxy\|Plain' ./internal/forge`, git 2.47.3, no network | 0 | pass | |
| PR's tests against `git.go` from `9c6ff7c` | 1 (expected) | 19 withheld cases fail; many only because the message changed | |
| env passthrough removed | 1 (expected) | 3 tests fail | |

## Credential probes

- All round-1 and round-2 cases, plus other malformed values, set in each of `HTTP_PROXY`, `http_proxy`,
  `HTTPS_PROXY` and `https_proxy`: every error is the withheld message, with neither user name nor password.
- `http://egress-factoryd:3128` and other plain values still show git's stderr.
- The pattern rejects `@`, `%`, paths, queries, fragments, whitespace and newlines. 600 generated accepted values
  ran through real git without one containing `@` or `%`; that run did not inspect the error text.

## Residual (disclosed in the spec and PR body)

A value that has lost its `@host` part has the form of a host and optional port, so git's output is shown:

| Value | git prints |
|---|---|
| `http://user:12345678` | `Unsupported proxy syntax in 'user:12345678'` (port out of range) |
| `http://user:1234` | `Could not resolve proxy: user` |
| `http://TOKENabc123` | `Could not resolve proxy: TOKENabc123` |

It has no user-name or password syntax, so it is not a proxy URL with credentials, and it follows from the approved
rule. The pattern also accepts an omitted port, a trailing `/` and an empty value; the option text said
`scheme://host:port`. A required port would withhold the third row, but not the first two. Reviewer judgement: an
omitted port is an ordinary plain proxy URL (the spec says `[:port]`), so the diff matches the decision.

## Spec trace

| Scenario | Given / When / Then | Test | file:line | Result |
|---|---|---|---|---|
| S237-1 | proxy stub / fetch with token / CONNECT, no Authorization | `TestGitFetchGoesThroughProxy` | `internal/forge/proxy_test.go:57` | pass |
| S237-2 | none or all six set / env built / clean env plus those set | `TestGitEnvPassesOnlyProxyVariables` | `internal/forge/proxy_test.go:75` | pass |
| S237-3 | proxy URL not plain / git fails / only the withheld message; all plain or empty, stderr kept | `TestGitErrorWithheldUnlessProxyIsPlain`, `TestGitErrorKeepsStderrForPlainProxy`, `TestOneUnplainProxyWithholdsStderr` | `internal/forge/proxy_test.go:105`, `:142`, `:173` | pass |

## CI on the reviewed SHA

agents, egress, go, images, compose-demo: pass (https://github.com/tmorais/software-factory/actions/runs/51048450735).
work-item: pass (https://github.com/tmorais/software-factory/actions/runs/51048450645).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`, closes #237, Pillar P03, ADR-0020, Step M1 #116, Spec set; only reviewer proof under `docs/proofs/` |
| 2 CI | pass | all checks green on `4b9afe7` |
| 3 Scope | pass | spec, `git.go`, `proxy_test.go` |
| 4 Invariants | pass | no workflow, charter, kill switch, budget or AWS change; no credentials added |
| 5 Decision hygiene | pass | no new technology (`regexp` is stdlib) |
| 6 Suite | pass | table above |
| 7 Spec match | pass | three scenarios traced; residual stated in the spec |
| 8 Hygiene | pass | no secrets or binaries; implementer commits cite P03 / ADR-0020 |

## Not covered

A live fetch or push through the real Squid proxy. The Go HTTP client's proxy errors are tracked in #239.
