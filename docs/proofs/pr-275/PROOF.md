# Proof of work: PR #275 (closes #268)

- PR: https://github.com/tmorais/software-factory/pull/275
- Reviewed SHA: `d64683c8d7f4fab9a00ed7cdedb33404bdd64445`; merge base `dbd68abcbf6c64feda515154192f65e0fa6f809b` (main at review)
- Date: 2026-12-23T20:57:19Z
- Python 3.15.3; go version go1.27.5 darwin/arm64; Docker version 29.10.2, build 57d3ebd
- Spec: docs/specs/230-agent-selfhost-toolchain.md. Pillar P06, ADR-0014.
- Route (ADR-0025): ordinary. Fresh read of the local factory: 17 Work Orders, temporal visibility ok, all on tmorais/factory-sandbox; none links this PR, branch, head or issue.
- P13: .proofs/memory/patterns.md (reviewed main f1b7e4a) was fresh against origin/main; lesson applied: check database skips against make test-pg, on the reviewer Postgres port.

## Commands (run by the reviewer at the reviewed SHA)

| Command | Exit | Result | Duration |
|---|---|---|---|
| make setup-agents | 0 | agents/.venv created | not timed |
| make lint | 0 | clean | 2s |
| make test | 0 | Go packages ok; 394 Python tests passed | 74s |
| go test -count=1 -json ./... (counts) | 0 | 915 pass, 0 fail, 42 skip (no PG_DSN) | not timed |
| pytest --junitxml (counts) | 0 | 394 passed, 0 skipped | 35s |
| make test-e2e | 0 | ok (-json: 7 pass, 0 skip) | 16s |
| make test-pg (rv-pg-275, own throwaway) | 0 | PASS, no skip or fail lines | 4s |
| make test-verify-agent-image (tags rv-275-agent-selfhost:test, rv-275-agent:test) | 0 | S230-4, S230-3, S230-1, S230-2 then PASS | 214s |

All 42 unit skips are database cases (pgaudit 11, lander 1, pgstore 30); each has a PASS line in pg.log.

Extra probes:
- main's old scripts/test-verify-agent-image.sh with the PR's tests: 14 failed, 3 passed (the S230-7 tests catch the defect).
- The new S230-4 command: exit 0 on the default agent image, exit 1 on the self-hosting image (which has Go and pytest).

## Spec trace

| Scenario | Then | Test | Result |
|---|---|---|---|
| S230-1 | make verify passes, no network, no .git | scripts/test-verify-agent-image.sh:96; agents/tests/test_agent_selfhost.py:25 | pass |
| S230-2 | broken Go or Python work fails | scripts/test-verify-agent-image.sh:101 | pass |
| S230-3 | same entrypoint, healthcheck, port, user, package names | scripts/test-verify-agent-image.sh:36; agents/tests/test_agent_selfhost.py:59 | pass |
| S230-4 | default agent has no Go and no pytest | scripts/test-verify-agent-image.sh:30; agents/tests/test_agent_selfhost.py:32; deploy/local/self_profile_test.go:121 | pass |
| S230-5 | only the self-hosting profile selects the image | deploy/local/self_profile_test.go:122 | pass |
| S230-6 | CI runs the image scenarios | .github/workflows/ci.yml:141 (job agent-image) | pass on the reviewed SHA |
| S230-7 | non-zero exit that names the unreadable image | agents/tests/test_agent_selfhost.py:53 (14 cases) | pass |

The merge with main kept both S230-6 and S230-7 in the spec.

## CI on the reviewed SHA

All pass: go, agents, compose-demo, egress, images, security, agent-image (https://github.com/tmorais/software-factory/actions/runs/51433739759) and work-item (https://github.com/tmorais/software-factory/actions/runs/51433739725).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #268; project has P06, ADR-0014, step, Spec |
| 2 CI | pass | all checks above green on d64683c8 |
| 3 Scope | pass | six files. Capturing the inspect calls and making the S230-4 pytest check positive go slightly past the issue's "package list" wording; both close the same fail-open in the same script, only tighten it, and are disclosed in the PR body |
| 4 Invariants | pass | no contract, charter, policy, workflow or agent runtime change; no test weakened; no credentials |
| 5 Decision hygiene | pass | no new technology; decision log untouched |
| 6 Suites | pass | table above, none rerun |
| 7 Spec match | pass | every scenario traced; the S230-7 behaviour is added to the spec in this PR |
| 8 Hygiene | pass | no secrets or binaries; both authored commits cite P06 ADR-0014 (the third is a plain merge of main) |
| 9 Security (ADR-0027) | pass | verdict pass, head d64683c8d7f4fab9a00ed7cdedb33404bdd64445, dispatch ctx_3cc4aa22fd31 (succeeded, claude-sonnet-5-6); findings critical 0, high 0, medium 0, low 0. Transcript shows it loaded its definition from origin/main and read the whole saved diff. clean checkout: not verifiable (workspace HEAD is main and its reflog does not show the reviewed head) |

Logs here are trimmed to the last 300 lines plus every FAIL, SKIP or panic line, with the exit status appended.
