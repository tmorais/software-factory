# PR #169 review for #155

Reviewed 7d1c74bd0251025ed7592a3e4f5ae8d1b08344e3 against merge base 62e867a30897c1c010c7bd6bfb256caccfd27bff on 2026-12-19 UTC. go version go1.27.5 darwin/arm64, Python 3.14.8, Docker version 29.10.2, build 57d3ebd.

## Review results

Changes requested. The trailing newline is included in the SHA256 and the in-memory verifier checks exact blob bytes. Three temporary fixture checks failed. No live publication, model inference in tests, or AWS calls were needed.

| Command | Exit | Passed / failed / skipped | Seconds |
|---|---|---|---|
| make lint | 0 | 1 target / 0 / 0 | 1.630 |
| make test | 0 | 446 Go and 148 Python / 0 / 28 Go | 39.049 |
| make test-e2e | 0 | 1 package / 0 / 0 packages | 15.524 |
| make test-pg | 0 | 68 tests and subtests / 0 / 0 | 3.018 |

Go counts include subtests from the JSON rerun. The unit suite skipped 27 database cases covered separately on isolated Postgres 16 and TestStartRefusesBusyConsolePort because port 18088 was occupied. The Python JUnit rerun also passed 148 tests.

## Scenario coverage

All locations refer to agents/tests/test_factory_proof.py. S112-8 covers only the local blob comparison here. Live reconciliation belongs to later work.

| Scenario | Given, action and expectation | Test and line | Result |
|---|---|---|---|
| S155-1 / S112-1 | Stage a canary and newline, freeze the sanitized bytes and hash exactly | test_stage_proof L58 | Pass |
| S155-2 / S112-2 | Reject unsafe input before hashing | test_unsafe_proof L82 | 12 passed, two additional probes failed |
| S155-3 | Match frozen bytes and head to return digest | test_publish_proof L137, test_cli L173 | Pass |
| S155-4 / S112-8 (partial) | Reject bad or missing blobs, moved head and changes after staging | test_publish_proof L137, test_cli L173 | Unit tests passed, CLI log replacement probe failed |
| S155-5 | Repeat stage and verification without changing bytes | test_stage_proof L58, test_publish_proof L137 | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, #155, project 2 In Review, P09, ADR-0025, self-hosting, docs/specs/155-proof-bundle.md |
| 2 CI | Pass | Six green checks on reviewed code |
| 3 Scope | Pass | Script, tests, child spec and only the parent spec from cc6b4d1 |
| 4 Invariants | Pass | No workflow or replay, contract, policy, kill switch, budget, agent restrictions or AWS changes. Model-free fixtures |
| 5 Decisions | Pass | Standard library, existing ADR-0024 and ADR-0025 |
| 6 Local suites | Pass | Four direct exits 0 with skips disclosed above |
| 7 Spec | Fail | S155-2 and S155-4 counterexamples below |
| 8 Hygiene | Pass | Synthetic canary, no generated binaries, P09 commits |

1. `scripts/factory_proof.py:87–95,120–129` accepts files the sanitizer skips. With a valid summary and a synthetic token in `.git/log`, both sanitizer passes printed clean. The unchanged token was still in the file and its digest appeared in `Bundle.files`. The sanitizer excludes every path containing `.git` at `scripts/sanitize_proof.py:143`. Reject skipped entries before hashing and fail on traversal errors instead of silently omitting unreadable directories. Test that no digest is computed (S155-2).
2. `scripts/factory_proof.py:93–95,120–127` treats a hard link as a safe regular file. Linking a log to an outside fixture changed the outside bytes and set its mode to 0444. Refuse multiply linked files before any sanitizer write or chmod. Assert outside bytes and permissions stay intact (S155-2).
3. `scripts/factory_proof.py:169–172` builds the CLI verification baseline from the current directory. Replacing a log after staging and keeping the original summary, digest and head produced exit 0. Carry the original file hashes from staging through a trusted manifest or caller input and test changed, added and removed logs through the CLI (S155-4).

## Serialized Claude Code validation

Local Ollama only, no hosted fallback. Each invocation reported its make target passed. Counts come from modelUsage.

| Target | Exit | Model | Input | Output | Cache read | Permission denials |
|---|---|---|---|---|---|---|
| lint | 0 | qwen3.8:27b | 551 | 140 | 971 | 0 |
| test | 0 | qwen3.8:27b | 1169 | 245 | 982 | 0 |
| test-e2e | 0 | qwen3.8:27b | 569 | 183 | 1027 | 0 |
| test-pg | 0 | qwen3.8:27b | 2851 | 490 | 1002 | 0 |

## Reviewed CI runs

- [work-item](https://github.com/tmorais/software-factory/actions/runs/50526705139/job/155903872015) — SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50525959149/job/155901541613) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50525959149/job/155901541586) — SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50525959149/job/155901541404) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50525959149/job/155901541684) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50525959149/job/155901541655) — SUCCESS
