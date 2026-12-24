# PR 323 review: changes requested (not merged)

- PR https://github.com/tmorais/software-factory/pull/323, issue #320
- Reviewed head d62da133462809574769ba83ca1af907ad25cddb, merge base 433474b8b325d5319bb7559add26ee52fdf5a7ae, 2026-12-24 (UTC)
- go version go1.27.5 darwin/arm64; Python 3.15.3; Docker 29.10.2, build 57d3ebd
- Route check: ordinary. The factory store has no Work Order targeting this repository or naming this PR or issue.
- Memory (P13): .proofs/memory/patterns.md at reviewed main 433474b8. Lesson applied: a green unit run can omit
  database cases, so skips were counted and the Postgres tests run.
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Why it is not merged

1. Gate 9: the security review of this head (dispatch ctx_87957b7fdd82) returned block: critical 0, high 0,
   medium 1, low 1. Details are in its private report.
2. Escalation: the diff adds credential handling and the needs-human question on #320 has no answer.

## Commands (detached worktree at the reviewed head)

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | | 8s |
| make lint | 0 | | 3s |
| make test | 0 | Go: 1276 PASS lines, 48 SKIP (all Postgres-backed, run by test-pg), 0 fail. Python: 472 passed, 0 skip | 99s |
| make test-e2e | 0 | 7 pass, 0 skip, 0 fail | 13s |
| make test-pg (own rv-pg-323, stopped after) | 0 | 141 pass, 0 skip, 0 fail | 5s |
| go test -count=1 -v (S320 tests; internal/api, scripts) | 0 | 59 PASS lines, 0 skip, 0 fail | |
| go test -race -count=1 ./internal/api | 0 | | |

The four suites ran in parallel. None failed, so none was rerun for load.

## Spec trace (docs/specs/320-decision-auth.md)

| Scenario | Given / When / Then | Test (file:line) | Result |
|---|---|---|---|
| S320-1 | owner digest / owner submits / 202, one run | internal/api/auth_test.go:81 | pass |
| S320-2 | digests / bad or unknown header / 401 or 403, no record, no run | internal/api/auth_test.go:89 | pass |
| S320-3 | waiting order / decision / identity and scope enforced | internal/api/auth_test.go:135 | pass |
| S320-4 | no or equal digests / either route / refused | internal/api/auth_test.go:170 | pass |
| S320-5 | unusable store / refused token / 401 or 403 first | internal/api/auth_test.go:189 | pass |
| S320-6 | repeated refusals / one window / bounded events, 503 without audit | internal/api/auth_test.go:203 | pass |
| S320-7 | no token / GET or validate / answers | internal/api/auth_test.go:227 | pass |
| S320-8 | local tooling / prepare and call / token private, off command lines, digests to factoryd only | scripts/demo_token_test.go:27,72,80; scripts/demo_argv_test.go:62,85,103,114,148; CI compose-demo | pass |
| S320-9 | running stack / workload without token / nothing accepted | scripts/egress-check.sh:105; CI egress (6 PASS lines) | pass |
| S320-10 | reviewer digest / reviewer submits / 202 in scope, else 403 audited | internal/api/auth_test.go:102 | pass |

Both test gaps from the review of 305c837b are closed: the S320-7 GET and validate calls now send no Authorization
header, and scripts/demo_argv_test.go asserts that the token is on no command line.

## CI on the reviewed head

| Check | Result | Run |
|---|---|---|
| go | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843469 |
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843477 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843488 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843601 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843223 |
| security | pass | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729843564 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/51673033367/job/159729842199 |
| agent-image | skipped by the workflow | https://github.com/tmorais/software-factory/actions/runs/51673033362/job/159729846107 |

## Gates

1. pass: base main, closes #320 only; project Pillar P09, ADR-0022, Step and Spec set. The issue body itself does
   not link the spec; the PR body and project Spec field do.
2. pass: every required check green.
3. pass: the diff matches the issue.
4. pass on the invariants; the diff adds credential handling, so it also needs the human answer.
5. pass: no new technology; decision-log.md untouched.
6. pass: table above.
7. pass: every scenario has a tagged test or check that ran.
8. pass: no secret patterns or binaries in the diff; commits cite P09.
9. FAIL: ctx_87957b7fdd82 succeeded, claude-sonnet-5-6, verdict block (0/0/1/1). Definition loaded first, all 1477
   diff lines read, merge base matches, no earlier dispatch on its terminal, workspace HEAD is main and its reflog
   lacks the reviewed head. Clean checkout: not verifiable. The only other verdict found for this PR is a pass on
   305c837b (ctx_1f949201481c).
