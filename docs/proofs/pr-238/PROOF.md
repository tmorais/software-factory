# Proof of work: PR #238 (issue #237)

**Verdict: changes requested.** Every suite is green, but gate 7 fails: git can print proxy credentials in a
re-encoded form that the redaction does not match.

| Field | Value |
|---|---|
| PR / issue | #238 / #237 |
| Reviewed SHA | `3e10831d377bc53a7c8272d0e6b6893de514cf59` |
| Merge base | `1d7f7a9816ced86335ecd26c729b63e3c78a8fde` |
| Date (UTC) | 2026-12-22 |
| Toolchain | go1.27.5 darwin/arm64; Python 3.15.3; Docker 29.10.2; git 2.98.0 (host), git 2.47.3 (`golang:1.26.12-trixie`) |
| Route | ordinary: the only Work Order targets `factory-sandbox` and is failed; none links #237 or #238 |
| Review round | 1 |

## Commands (all on the reviewed SHA)

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | | 2s |
| `make test` | 0 | Python 232 passed | 37s |
| `make test-e2e` | 0 | | 13s |
| `make test-pg` (own `rv-pg-238`, stopped after) | 0 | 112 `--- PASS`, 0 FAIL, 0 SKIP | 4s |
| `go test -count=1 -json ./...` | 0 | 868 pass, 0 fail, 42 skip (pgaudit 11, pgstore 30, lander 1: no PG DSN; run by `make test-pg`) | |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 4 pass | |
| `pytest -q --junitxml` in `agents` | 0 | 232 passed | 16s |
| forge, agenthttp, cicontainer tests with hostile proxy variables set | 0 | | |
| Mutation: env passthrough removed, `go test -run Proxy ./internal/forge` | 1 (expected) | all three new proxy tests that run git or build its env failed | |

Committed logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Finding: proxy credentials reach git errors (gate 7, S237-3)

`internal/forge/git.go`, `redactProxy`, replaces the raw userinfo and the percent-decoded password. git decodes the
userinfo and encodes it again (upper-case hex; `+`, `!`, `=`, `@` and `\` become `%xx`), so neither form matches,
and the user name is never decoded or encoded at all.

Method: a temporary test (removed afterwards) ran real `git fetch` against the PR's own 407 proxy stub, on both git
versions above, with the same results. Below, `(at)` stands for the at-sign and `HOST` for the stub address.

| `HTTPS_PROXY` | What the error from `Git.Run` contains |
|---|---|
| `http://bob+ci(at)HOST` (valid URL) | `http://bob%2Bci(at)HOST` |
| `http://AbC+dEf=(at)HOST` (valid URL, token as user name) | `http://AbC%2BdEf%3D(at)HOST` |
| `http://CORP%5cbob(at)HOST` (valid URL) | `http://CORP%5Cbob(at)HOST` |
| user `bob(at)corp.example` (unencoded), password `s3cr+et=pw` | `bob(at)corp.example:s3cr%2Bet%3Dpw%40HOST` (whole password) |
| same user, password `s3cr%2fetpw` | `...:s3cr%2Fetpw%40HOST` |
| same user, password `s3cr!etpw` | `...:s3cr%21etpw%40HOST` |

The compose proxy URLs carry no credentials, so the running local profile does not expose anything today.

The tests miss this because no case uses a character that git re-encodes.

## Other checks

- Only the six proxy variables are added; with none set the environment equals the previous fixed list
  (`TestGitEnvPassesOnlyProxyVariables`, and by reading `env`). `ALL_PROXY` and `GIT_SSL_NO_VERIFY` stay out.
- Safety flags, config isolation and the per-command token header are unchanged in the diff. The stub test shows the
  `CONNECT` request carries no `Authorization` header.
- `git` is executed in one place (`runRaw`), so all git errors pass through the redaction.
- Possible follow-up in `internal/forge/github.go`: not reproduced. A standalone program with four malformed
  credentialed `HTTPS_PROXY` values printed none of the credentials. Go either ignored the value or failed to dial. No issue needed.

## Spec trace

| Scenario | Given / When / Then | Test | Location | Result |
|---|---|---|---|---|
| S237-1 | stub proxy / fetch with token / CONNECT, no Authorization | `TestGitFetchGoesThroughProxy` | `internal/forge/proxy_test.go:56` | pass |
| S237-2 | none or six variables / build env / only those added | `TestGitEnvPassesOnlyProxyVariables` | `internal/forge/proxy_test.go:74` | pass |
| S237-3 | credentialed proxy / git fails / no password, no user | `TestGitErrorHidesProxyCredentials`, `TestRedactProxyPercentEncodedPassword` | `internal/forge/proxy_test.go:104`, `:132` | tests pass; **contract violated** by the cases above |

## CI on the reviewed SHA

All green. Run https://github.com/tmorais/software-factory/actions/runs/51036657977 (agents, compose-demo, egress,
go, images) and https://github.com/tmorais/software-factory/actions/runs/51036657878 (work-item).

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base `main`, closes only #237; project has P03, ADR-0020, M1 #116 and the matching Spec |
| 2 | CI | pass | six checks green on the reviewed SHA |
| 3 | Scope | pass | three files: spec, `git.go`, `proxy_test.go` |
| 4 | Invariants | pass | no workflow, gate, budget, kill switch or contract change; no real credentials |
| 5 | Decision hygiene | pass | no new technology; decision log untouched |
| 6 | Full suite | pass | table above |
| 7 | Spec match | **fail** | S237-3 and the Contract say no user name or password appears; the cases above do |
| 8 | Hygiene | pass | test credentials are fake; commit cites P03 and ADR-0020 |

## Not covered

- A live fetch or push through the Squid proxy, and `make egress-check` locally (the CI `egress` job passed).
