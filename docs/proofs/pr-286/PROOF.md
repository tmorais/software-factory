# Proof of work: PR #286

- PR #286, closes #255 (Pillar P08, ADR field set, Step security-scanners). Spec: `docs/specs/255-security-scanners.md`.
- Reviewed head `3ae259220a50ab5c2410ecacf0cabbed083ad86b`, merge base `e9968cd1ae82dd4f72a81df78937e9cc03afa746` (equal to main at review).
- Date: 2026-12-23 (UTC). go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2.
- Route: ordinary PR. 17 Work Orders read from the local factory, all target tmorais/factory-sandbox; none links this PR or issue.
- P13 memory: the brief (reviewed main f1b7e4a) was treated as outdated per the assignment; source `docs/diary/lessons.md`.
  Lessons applied: separate JSON counts, and `scripts/reviewer-pg.sh` with a dedicated port.
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Commands (run by the reviewer on the head)

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | | 2s |
| `make test` | 0 | Go and Python ok; 379 Python passed | 67s |
| `go test -count=1 -json ./...` | 0 | 915 pass, 0 fail, 42 skip (every skip: no Postgres DSN, run by `make test-pg`) | |
| `pytest -q --junitxml` | 0 | 379 passed (25 in the new test file, 0 failed or skipped) | 34s |
| `make test-e2e` | 0 | ok | 14s |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 7 pass, 0 fail, 0 skip | |
| `make test-pg` (throwaway Postgres, port 55286) | 0 | 112 PASS, 0 SKIP | 5s |
| `make security` | 0 | five scanners PASS | |
| `make security ARGS=--self-test` | 0 | every scanner reported its planted sample | |

Not run locally: `make test-integration`, Compose demo, egress and image checks (no related code changed; the CI jobs are green). No inference tests (no model code).

## Spec trace

| Scenario | Then | Test (`agents/tests/test_security_scan.py`) | Result |
|---|---|---|---|
| S255-1 allowed counts pass | exit 0 | `test_allowed_counts_pass`, line 36 | pass |
| S255-2 new finding fails | exit 1, names scanner and counts | `test_a_new_finding_fails`, line 42 | pass |
| S255-3 stale baseline fails | exit 1 | `test_a_stale_baseline_fails`, line 53 | pass |
| S255-4 unrun scanner fails closed | exit 2, never PASS | lines 62, 82, 102 | pass |
| S255-5 no details in public log | names, severities, counts, verdicts only | line 112 | pass |
| S255-6 details local only | refused under CI, exit 2 | line 126 | pass |
| S255-7 planted samples | every scanner must report | line 134, plus the real self-test above and in CI | pass |

## Other checks

- Baseline against current main: the branch's scan script and baseline were run on a clean checkout of main. The static analyzers gave the same findings on main and on the head (same rules and files, not only the same counts), so the PR hides nothing it introduces. On main only the Go dependency scanner fails; the `golang.org/x/net` update fixes it.
- Public logs: the security job logs of all four heads that ran it, the PR body and the baseline hold scanner names, severities and counts only. No rule, file or line of an existing finding.
- The job is reporting only: it is not in the required status checks of the active ruleset, and it has `contents: read`, no secrets and no uploads.
- Owner approval: [approved](https://github.com/tmorais/software-factory/issues/255#issuecomment-7992859000) directly under [the question](https://github.com/tmorais/software-factory/issues/255#issuecomment-7992549318). It covers the four scanners, the single read-only job and the ADR. The `golang.org/x/net` update is not part of that question: it is a patch of an existing dependency, needed for the new gate to start clean, so it is judged under scope. `x/crypto` in `test/e2e` follows from it, and `google.golang.org/protobuf` moved to a direct requirement by `go mod tidy`.

## CI on the reviewed head

All success: [go](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894137826), [agents](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894137456), [compose-demo](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894137802), [egress](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894138016), [images](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894137782), [agent-image](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894138069), [security](https://github.com/tmorais/software-factory/actions/runs/51422423020/job/158894137981), [work-item](https://github.com/tmorais/software-factory/actions/runs/51422433210/job/158894171266).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 base and link | pass | base main; closes only #255; Pillar, ADR, Step and Spec set; Spec linked from the issue's project item and the PR body |
| 2 CI | pass | all checks green on the head |
| 3 scope | pass | scanners, script, tests, job, ADR, spec and the dependency patch they need |
| 4 invariants | pass | no contract, charter, workflow, budget or kill-switch change; no test weakened; no credentials |
| 5 decisions | pass | ADR-0029; decision log matches the generator; owner approval above |
| 6 suites | pass | table above |
| 7 spec | pass | S255-1 to S255-7 traced |
| 8 hygiene | pass | no secrets or binaries; authored commits cite pillar and ADR IDs (a main merge commit does not; squash drops it) |
| 9 security | pass | dispatch `ctx_94ef8b437001`, succeeded, `claude/claude-sonnet-5-6`; head `3ae25922`; 0 critical, 0 high, 0 medium, 1 low; no other security review of this PR found; clean checkout: not verifiable |
