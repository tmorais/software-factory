# PR #169 second review for #155

Reviewed 37355735c811389fdd180c0b6f6d375471fc13f1 against merge base 62e867a30897c1c010c7bd6bfb256caccfd27bff on 2026-12-19 UTC. Go 1.27.5 darwin/arm64, Python 3.14.8, Docker 29.10.2.

All three [original findings](https://github.com/tmorais/software-factory/pull/169#issuecomment-7873681476) are fixed. Changes requested for the remaining error contract in [spec 155](../../specs/155-proof-bundle.md). No live publication or AWS calls.

## Independent checks

The probes used a temporary repo root, synthetic data and a hash function that fails if called on unsafe evidence. A skipped .git/log, an outside hard link and an unreadable subdirectory all raised ProofError before hashing. Outside bytes and mode 0640 survived. Separate CLI processes accepted the original and restored log and refused changed, added and removed logs with unchanged summary, digest and head.

- scripts/factory_proof.py L107 reads a mode 000 regular log without translating PermissionError. The caller expecting ProofError cannot handle the refusal as specified. Normalize filesystem errors at the public staging and verification boundaries, including reads during hashing, and test with an unreadable file before hashing.
- scripts/factory_proof.py L144–150 indexes the decoded manifest without checking its type. Replacing the external manifest with JSON [] raises TypeError and prints a traceback. Validate the top-level object before indexing and assert a clean refusal with exit 1. Neither case accepted bad evidence.

## Local evidence

| Command | Direct exit | Pass | Fail | Skip | Seconds |
|---|---|---|---|---|---|
| make lint | 0 | 1 target | 0 | 0 | 3.005 |
| make test | 0 | 480 Go including subtests and 151 Python | 0 | 28 Go | 92.44 |
| make test-e2e | 0 | 1 package | 0 | 0 packages | 19.425 |
| make test-pg | 0 | 68 including subtests | 0 | 0 | 3.537 |

The Go JSON and Python JUnit reruns supply the counts. Postgres on isolated port 55169 covered the 27 database skips. TestStartRefusesBusyConsolePort skipped because 18088 was occupied. The wrapper summary overlooked skips. Logs are trimmed to 300 lines plus failure and skip lines. Raw output stays local.

## Scenario trace

All tests are in agents/tests/test_factory_proof.py.

| Scenario | Given, action and expectation | Test and line | Result |
|---|---|---|---|
| S155-1 / S112-1 | Stage a canary with newline, freeze and hash sanitized bytes | test_stage_proof L58, test_cli L195 | Pass |
| S155-2 / S112-2 | Reject unsafe inputs before hashing | test_unsafe_proof L82 | 15 passed, additional unreadable regular file probe raised the wrong exception |
| S155-3 | Verify matching bytes and head, return digest | test_publish_proof L158, test_cli L195 | Pass |
| S155-4 / S112-8 local comparison | Refuse blob, head and log changes | test_publish_proof L158, test_cli L195 | Pass, malformed manifest separately triggered traceback |
| S155-5 | Repeat staging and verification without changing bytes | test_stage_proof L58, test_publish_proof L158 | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, #155, project 2 In Review, P09, ADR-0025, self-hosting and matching spec |
| 2 CI | Pass | Six checks on reviewed code, branch behind main |
| 3 Scope | Pass | Proof script, tests and specs, prior reviewer evidence |
| 4 Invariants | Pass | Local fixtures only, no workflow, policy, budget, kill switch, agent or AWS changes |
| 5 Decisions | Pass | Standard library under ADR-0024 and ADR-0025 |
| 6 Suites | Hold | Direct exits 0, one uncovered console skip |
| 7 Spec | Fail | Error contract above |
| 8 Hygiene | Pass | Synthetic fixtures, P09 commits, no generated binaries |

## Local Ollama wrapper

| Target | Claude exit | Model | Input | Output | Cache read | Permission denials |
|---|---|---|---|---|---|---|
| lint | 0 | qwen3.8:27b | 722 | 133 | 762 | 0 |
| test | 0 | qwen3.8:27b | 1150 | 212 | 951 | 0 |
| test-e2e | 0 | qwen3.8:27b | 569 | 211 | 992 | 0 |
| test-pg | 0 | qwen3.8:27b | 2451 | 327 | 1386 | 0 |

## CI on 3735573

- [agents](https://github.com/tmorais/software-factory/actions/runs/50532561082/job/155922145208) SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50532561082/job/155922145286) SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50532561217/job/155922145379) SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50532561082/job/155922145277) SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50532561082/job/155922145310) SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50532561082/job/155922144946) SUCCESS
