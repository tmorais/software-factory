# PR 323 review: all gates pass

- PR https://github.com/tmorais/software-factory/pull/323, issue #320, third review round
- Reviewed head 50e92c04ab99d89347b490b06b9a13320ab5ee79, merge base 433474b8b325d5319bb7559add26ee52fdf5a7ae, 2026-12-28 (UTC)
- go version go1.27.5 darwin/arm64; Python 3.15.3; Docker 29.10.2, build 57d3ebd
- Route check: ordinary. The factory store, read with SELECT only, has no Work Order targeting this repository or naming this branch or head.
- Memory (P13): .proofs/memory/patterns.md at reviewed main 433474b8, current. Lesson applied: a green unit run can omit database cases, so skips were counted and the Postgres tests run.
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line. e2e.log is the verbose rerun.

## Commands (detached worktree at the reviewed head)

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | | |
| make lint | 0 | | 26s |
| make test | 0 | Go and Python; Python 472 passed | 66s |
| go test -count=1 -v ./... (counts for make test) | 0 | 23 packages ok, 1276 PASS lines, 48 SKIP (all "FACTORY_TEST_PG_DSN not set", run by test-pg), 0 fail | |
| make test-e2e | 0 | | 14s |
| go test -count=1 -v ./... in test/e2e | 0 | 7 pass, 0 skip, 0 fail | |
| make test-pg (own rv-pg-323, stopped after) | 0 | 141 pass, 0 skip, 0 fail | 5s |
| go test -count=1 -v (S320 tests; internal/api, scripts) | 0 | 78 PASS lines, 0 skip | |
| go test -race -count=1 ./internal/api | 0 | | |

lint, test, test-e2e and test-pg ran in parallel. None failed, so none was rerun for load.
Not run locally: the Compose demo and make egress-check (the gate takes compose-demo from CI; egress is the CI job below).

## Spec trace (docs/specs/320-decision-auth.md)

| Scenario | Given / When / Then | Test (file:line) | Result |
|---|---|---|---|
| S320-1 | owner digest / owner submits / 202, one run | internal/api/auth_test.go:81 | pass |
| S320-2 | digests / bad or unknown header / 401 or 403, no record, no run | internal/api/auth_test.go:89 | pass |
| S320-3 | waiting order / decision / identity and scope enforced | internal/api/auth_test.go:135 | pass |
| S320-4 | no or equal digests / either route / refused | internal/api/auth_test.go:170 | pass |
| S320-5 | unusable store / refused token / 401 or 403 first | internal/api/auth_test.go:189 | pass |
| S320-6 | repeated refusals / one window / unknown callers bounded, owner and reviewer always recorded, 503 without audit | internal/api/auth_test.go:203 | pass |
| S320-7 | no token / GET or validate / answers | internal/api/auth_test.go:244 | pass |
| S320-8 | local tooling / prepare and call / token private, off command lines, digests to factoryd only | scripts/demo_token_test.go:27,72,80; scripts/demo_argv_test.go:62,85,103,114,148; CI compose-demo | pass |
| S320-9 | running stack / workload without token / nothing accepted | scripts/egress-check.sh:105; CI egress | pass |
| S320-10 | reviewer digest / reviewer submits / 202 in scope, else 403 audited | internal/api/auth_test.go:102 | pass |

## Earlier rounds

- 305c837b: S320-7 sent the owner token on its GET calls; it now sends none. S320-8 had no command-line assertion; scripts/demo_argv_test.go adds it.
- d62da133: the security block on that head is reported fixed by the passing security review of this head.

## CI on the reviewed head

| Check | Result | Run |
|---|---|---|
| go | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745465 |
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745509 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745551 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745520 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745136 |
| security | pass | https://github.com/tmorais/software-factory/actions/runs/51674142776/job/159733745789 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/51674142787/job/159733503378 |
| agent-image | skipped by the workflow | |

## Gates

1. pass: base main, closes #320 only; project Pillar P09, ADR-0022, Step and Spec set; PR body links the spec. The issue body asks for a spec without linking the file.
2. pass: every required check green.
3. pass: the diff matches the issue.
4. pass: invariants hold. Changed assertions (401 for a missing token, by must be the token identity) follow the specified behaviour.
5. pass: no new technology; decision-log.md untouched.
6. pass: table above.
7. pass: every scenario has a tagged test or check that ran.
8. pass: no secret patterns, binaries or compaction markers in the diff; commits cite P09.
9. pass: ctx_70426ef8c942 succeeded, claude-sonnet-5-6, verdict pass, critical 0, high 0, medium 0, low 1. It loaded its definition first and read the 2348-line diff from the merge base; no earlier dispatch on its terminal; workspace HEAD is main and its reflog lacks the head; clean checkout: not verifiable. Other verdicts: 305c837b pass, d62da133 block (answered). The transcript was read with Orca's clipping of oversized text.

## Escalation

The diff handles credentials and this is a third round. The owner replied "approved" on #320 (2026-12-28T20:46:04Z) directly under the needs-human question of 2026-12-24T21:55:59Z, which asks for the token rule, the audited refusals, a third round and the merge. The local throwaway token is behaviour 7 of the issue. .github/workflows is not edited.

## Follow-ups

- One low security finding is open; details are in the private report.
- docs/specs/320-decision-auth.md still says Status Proposed and lists the needs-human question as open.

The proof was committed from a detached HEAD at the branch head, because another worktree holds the branch; the push is a fast-forward.
