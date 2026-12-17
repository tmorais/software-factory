# Pre-push screening for agent changes

PR #83 closes #65. Reviewed 1977be7b582042bb46a39d88aabdbe09113eaff2 against 03e87f4ed85c3af5a5b4842cbf54c4324dcaf9a6 on 2026-12-17 UTC. Go 1.27.5 darwin/arm64, Python 3.14.8 for tests, system Python 3.9.6, Docker 29.10.2.

## Independent runs

| Command | Exit | Passed | Failed | Skipped | Duration |
|---|---:|---|---:|---:|---:|
| make lint | 0 | format and vet | 0 | 0 | 1s |
| make test | 0 | 462 Go and 116 Python | 0 | 0 | 36s |
| make test-e2e | 0 | 1 Temporal | 0 | 0 | 9s |
| make test-pg | 0 | 68 Postgres | 0 | 0 | 2s |

Go counts include subtests, checked via separate JSON runs. Python results captured as JUnit. Isolated PostgreSQL on loopback port 55083. Logs retained to 300 trailing lines plus all FAIL, SKIP and panic matches. All four fit in full before sanitization.

## Spec trace

[Spec 65](../../specs/65-prepush-check.md). Tests under `internal/agenthttp/`.

| ID | Given, action and expected result | Test | Source | Result |
|---|---|---|---|---|
| S65-1 | Forbidden workflow edit fails before branch creation | TestForbiddenPathFailsBeforePush | prepush_test.go:56 | Pass |
| S65-2 | Staged credential causes refusal without quoting the value | TestSecretFailsBeforePushAndIsNeverQuoted, TestEverySecretRuleFires | prepush_test.go:77,300 | Pass |
| S65-3 | A clean edit pushes and opens a PR | TestCleanChangeStillPushes | prepush_test.go:95 | Pass |
| S65-4 | Rejected Auto-Fix leaves original head intact | TestAutoFixRunsTheSameCheck | prepush_test.go:109 | Pass |
| S65-5 | Workspace glob cases give the expected forbidden decisions | TestGlobSemanticsMatchTheSandbox | prepush_test.go:131 | Pass |
| S65-6 | Forbidden rename or deletion leaves no remote branch | TestRenamesAndDeletionsOfForbiddenFilesAreBlocked | prepush_test.go:174 | Pass |
| S65-7 | Path and line caps reject oversized diffs, at-cap changes still checked | TestCheckIsBoundedByTheStagedDiff | prepush_test.go:203 | Pass |
| S65-8 | A refusal emits one safe event and survives missing or failing audit | TestRefusalIsAudited | prepush_test.go:260 | Pass |
| S65-9 | Hybrid initial and Auto-Fix attempts refuse forbidden edits and credentials before outbound review, preserving charged cost | TestHybridScreensBeforeReview | hybrid_test.go:147 | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 | Pass | main, one linked issue #65, project P08, ADR-0014, self-hosting, same spec URL. |
| 2 | Pass | All six checks on reviewed head passed, including compose-demo. |
| 3 | Pass | Staged checks, matcher, audit wiring, spec and tests only. |
| 4 | Pass | Existing cold and hybrid paths retain budget, tree pinning and kill checks. TestHybrid stop cases and self-host tests passed after #82. |
| 5 | Pass | No technology or decision reversal. Regenerated decision log is unchanged. |
| 6 | Pass | All four independent commands passed. |
| 7 | Pass | Nine scenarios verified above, including eight hybrid refusal combinations. |
| 8 | Pass | P08 and ADR commit references. Fixtures synthesize tokens. No credentials or binaries in diff. |

## CI on the reviewed SHA
- [agents](https://github.com/tmorais/software-factory/actions/runs/50165791127/job/154700512360) passed
- [go](https://github.com/tmorais/software-factory/actions/runs/50165791127/job/154700511898) passed
- [egress](https://github.com/tmorais/software-factory/actions/runs/50165791127/job/154700512224) passed
- [images](https://github.com/tmorais/software-factory/actions/runs/50165791127/job/154700512239) passed
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50165791127/job/154700512589) passed
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50165791263/job/154700511283) passed
