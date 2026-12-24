# Proof of work: PR #312, issue #309 (P06, ADR-0014)

- Reviewed SHA: a21f70cdc1ac468aa00f65206eb572d8c5d5dd11
- Merge base: ebcc450edfecd3bf0d36461b9b95fc44ffe4a2d2
- Date (UTC): 2026-12-24
- go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd
- Diff: `.github/workflows/ci.yml` (+25/-2), `Makefile` (+2/-2)
- Route: ordinary. The local factory lists 17 Work Orders, all for tmorais/factory-sandbox.
- P13: `.proofs/memory/patterns.md` was outdated, so `docs/diary/lessons.md` was read. Lesson applied: database tests that skip in one run must be seen to pass in the Postgres run.

## Commands (run locally at the reviewed SHA)

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | installed | not timed |
| `make lint` | 0 | clean | 2 s |
| `make test` | 0 | Go ok (results may come from the local cache), pytest 435 passed | 63 s |
| `make test-go GO_TEST_FLAGS=-count=1` | 0 | 21 packages ok, 0 `(cached)` | not timed |
| `go test -count=1 -json ./...` | 0 | 1127 pass, 48 skip (need Postgres), 0 fail | not timed |
| `make test-e2e` | 0 | ok | 13 s |
| `go test -count=1 -json ./...` in test/e2e | 0 | 7 pass, 0 skip, 0 fail | not timed |
| `make test-pg` (container rv-pg-312) | 0 | 141 PASS lines, 0 FAIL, 0 SKIP; all 48 skipped tests above passed here | 4 s |
| `pytest -q --junitxml` | 0 | 435 passed | 36 s |

Logs here keep the last 300 lines plus every `FAIL`, `SKIP` or `panic` line.

## Spec trace
Exempt: CI performance, no behaviour change.

| Issue #309 "Done when" | Evidence | Result |
|---|---|---|
| Second run with unchanged go.sum restores the cache and downloads no modules or toolchain | run 51427415082 attempts 2 to 4: exact hit, 0 `go: downloading` (attempt 1: 187) | met on the PR scope; a hit from main can only be seen after merge |
| CI unit test log has no `(cached)`; tests and "must run" guards unchanged | `go` job of run 51509075248 has 0 `(cached)`; the diff changes no test or guard | met |
| Job time before and after over three runs, and total cache size | tables below | met |
| `compose-demo` stays under 180 s | 167 s on the reviewed SHA | met, with variance noted below |

Behaviours checked: the save step needs a push to main, all earlier steps passed and no exact hit; the two other `setup-go` jobs have `cache: false`; `GO_TEST_FLAGS` is empty by default (`make -n test-go` prints `go test  ./...`); `actions/cache` v4.3.0 resolves to the pinned SHA 0057852bfaa89a56745cba8c7296529d2fc39830.

## Measurements checked against the run logs (seconds)

| Run | `go` job | lint | unit | e2e | `go: downloading` |
|---|---|---|---|---|---|
| main 51416250723 | 294 | 25 | 30 | 206 | 152 |
| main 51410358541 | 286 | 25 | 28 | 203 | 152 |
| main 51421929181 | 259 | 21 | 27 | 178 | 152 |
| PR 51427415082 attempt 1 (cold) | 262 | 56 | 26 | 137 | 187 |
| attempt 2 (exact hit) | 72 | 0 | 18 | 9 | 0 |
| attempt 3 (exact hit) | 77 | 1 | 17 | 9 | 0 |
| attempt 4 (exact hit) | 70 | 1 | 18 | 9 | 0 |
| reviewed SHA 51509075248 (cold) | 233 | 51 | 26 | 124 | not counted |

The warm attempts ran a temporary commit (c197246) that differs from the final workflow only in the save condition. They are a best case: same commit, exact key.

Cache: the entry is 739252829 bytes; the repository held 16 entries, 10491658559 bytes, at review time. The body's earlier totals and the removed entry were not re-verified.

`compose-demo`: 167 s on the reviewed SHA, 194 s on 17887545 (run 51504154124), 145 s on c197246. Recent main runs took 99 to 162 s. It no longer restores a Go cache here, so little margin remains under 180 s.

## CI on the reviewed SHA
https://github.com/tmorais/software-factory/actions/runs/51509075248 : go 233 s, agents 73 s, compose-demo 167 s, images 133 s, egress 159 s, security 261 s, all passed; agent-image skipped (main only). work-item passed (run 51509075281).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Work item | pass | closes #309 only; P06, ADR-0014, Step set; In Review |
| 2 Scope | pass | two files, both for #309 |
| 3 CI | pass | all required checks green on the reviewed SHA |
| 4 Guardrails | pass | `ci.yml` change covered by the owner's decision of 2026-12-23 on #309; the PR's `.github` and `Makefile` changes are identical at db2e881 (approved state) and a21f70c |
| 5 Invariants | pass | no Go, contract, charter or workflow-determinism change; no permission or secret added |
| 6 Local suites | pass | table above |
| 7 Spec | pass | exempt, recorded in body and project |
| 8 Hygiene | pass | no secrets or binaries; content commits cite P06 |
| 9 Security | pass | dispatch ctx_d38910311edf, head a21f70c, verdict pass: critical 0, high 0, medium 0, low 1. Worker loaded its definition from origin/main and read the whole diff; no other review of this PR found. clean checkout: not verifiable |

## Not verified
- A cache restore from main, the bucket fallback and Go's 5-day trim: visible only after merge and over time.
- `actionlint` and image builds were not run locally (CI built the images).
