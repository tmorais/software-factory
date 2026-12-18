# Proof of work: PR #108 (closes #107) - verdict: CHANGES REQUESTED

- Reviewed SHA: 109d09caf477f92d29e75143d1120fa293dd16c3; merge base: ea26890191f0b18ab5574ebe231f3e4df8210990
- Date (UTC): 2026-12-18. Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Logs trimmed to the final 300 lines plus FAIL/SKIP/panic lines.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go ok, Python 128 passed |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-108, port 55108) | 0 | 68 PASS, 0 SKIP |
| `python3 scripts/sanitize_proof.py --check docs/proofs` (the CI step, ci.yml:62) | 2 | FAIL: refused by the new guard (ci-repro.log) |

## Spec trace (S107)
| Scenario | Test | Result |
|---|---|---|
| S107-1 empty path | test_empty_path_is_refused | pass |
| S107-2 root and home | test_root_and_home_are_refused | pass |
| S107-3 outside or non-dir | test_non_directories_and_outside_directories_are_refused | pass |
| S107-4 valid dirs | test_valid_proof_directories_still_work, test_symlinked_files_inside_a_proof_directory_are_not_rewritten | pass |
| S107-5 chain stops | test_commit_chain_stops_on_an_empty_path_variable | pass |

## CI on the reviewed SHA
agents: FAIL (https://github.com/tmorais/software-factory/actions/runs/50382243555/job/155437869565), images pass, compose-demo pass, work-item pass, go and egress pending at review time.

## Gates
1 base/link/spec/owner decision: pass (owner "Approved. Owner Decision 2026-12-18." under the needs-human comment; head unchanged).
2 CI: FAIL. The `agents` job step `python3 scripts/sanitize_proof.py --check docs/proofs` exits 2, because the guard refuses the proofs root itself. Reproduced locally.
3 scope: pass. 4 invariants: pass. 5 decision hygiene: pass. 6 local suite: pass (table above).
7 spec match: pass for S107-1..5, but no scenario covers the CI scan of the whole `docs/proofs` tree.
8 hygiene: pass.
