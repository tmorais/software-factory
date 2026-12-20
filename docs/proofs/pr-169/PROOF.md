# Proof of work: PR #169 (closes #155, parent #112)

| Field | Value |
|---|---|
| PR | #169 `P09: Stage and verify sanitized factory proof bytes` |
| Issue | #155 (Pillar P09, ADR-0025, Step self-hosting, Spec docs/specs/155-proof-bundle.md) |
| Reviewed SHA | 9df13d160e298ff57370a66845c1995125829dd7 (head after `gh pr update-branch`, was BEHIND main) |
| Merge base | 43ef131ba0f1bf6a8bed31c81f0803077d0dab0b (origin/main at review) |
| Date (UTC) | 2026-12-20 |
| Toolchain | go1.27.5 darwin/arm64, Python 3.15.3 (agents venv), Docker 29.10.2 |
| Review round | 3 (see "Accepted findings") |

## Commands (run by the reviewer in a detached worktree at the reviewed SHA)
| Command | Exit | Result | Duration |
|---|---|---|---|
| `make lint` | 0 | pass (gofmt clean, go vet clean) | <1s |
| `make test` | 0 | pass: Go all ok, Python 151 passed, 0 skipped | 12s |
| `make test-e2e` | 0 | pass (real in-process Temporal) | 5s |
| `make test-pg` (throwaway `rv-pg-169`, 127.0.0.1:55169) | 0 | pass, no FAIL/SKIP | 2s |
| `go test -json ./...` | 0 | 0 fail; 32 skips are DB tests that need `PG_DSN`, covered by `make test-pg` | n/a |

Logs are trimmed to the last 300 lines plus every FAIL/SKIP/panic line. Full raw logs stay in the reviewer's local `.proofs/`.
No model, Ollama or AWS call was made. Not run: live publication, Project Proof write, review decision (#158/#161, out of scope).

## Spec trace (docs/specs/155-proof-bundle.md; parent S112-1/2/8)
| Scenario | Given / When / Then | Test | Location | Result |
|---|---|---|---|---|
| S155-1, S112-1 | staged dir with canary and logs; stage; sanitized, read-only, digest of exact PROOF.md bytes | `test_stage_proof`, `test_cli` | agents/tests/test_factory_proof.py:56-58, 195 | pass |
| S155-2, S112-2 | unsafe path, symlink, bad head, empty PROOF.md, non-text, hard link, `.git` path, sanitizer error, residue; stage; ProofError before hashing | `test_unsafe_proof` (parametrized) | agents/tests/test_factory_proof.py:75-82 | pass for the cases listed; an unreadable (mode 000) file is NOT translated, see finding 1 |
| S155-3 | blob identical, head unchanged; verify; returns digest | `test_publish_proof`, `test_cli` | agents/tests/test_factory_proof.py:154-158, 195 | pass |
| S155-4 | tampered/truncated/missing blob, moved head, changed staged file; verify; ProofError | `test_publish_proof`, `test_cli` | agents/tests/test_factory_proof.py:154-158, 195 | pass; malformed manifest shape not handled, see finding 2 |
| S155-5, S112-8 | repeat verification; same digest, bytes unchanged | `test_publish_proof` | agents/tests/test_factory_proof.py:156-158 | pass |

## Accepted findings (carried from rounds 1-2, confirmed still present at the reviewed SHA by independent probe)
1. `scripts/factory_proof.py` `_inspect`: a mode 000 regular log raises `PermissionError` instead of a safe `ProofError` (spec 155 Contract). Follow-up: #182.
2. `scripts/factory_proof.py` `load_manifest`: manifest `[]` raises `TypeError` (traceback) instead of exit 1 with a safe message. Follow-up: #183.
Both refuse the input (fail closed); neither leaks content or hashes unsafe bytes.

## CI on the reviewed SHA
| Check | Result | Run |
|---|---|---|
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/50640869899/job/156260555555 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/50640869899/job/156260555170 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/50640869899/job/156260555513 |
| go | pass | https://github.com/tmorais/software-factory/actions/runs/50640869899/job/156260555423 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/50640869899/job/156260555412 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/50640869981/job/156260555261 |

## Gates
| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base main; `Closes #155`; project item has P09, ADR-0025, self-hosting, Spec link; `Spec:` line matches; prior reviewer proof dir replaced by this one |
| 2 | CI | pass | six checks green on the reviewed SHA |
| 3 | Scope | pass | only scripts/factory_proof.py, its test, spec 155 and the proof dir |
| 4 | Invariants | pass | no workflow, charter, policy, contract, credential or AWS change; stdlib only |
| 5 | Decision hygiene | pass | no new technology, decision-log untouched |
| 6 | Local suite | pass | lint, test, test-e2e, test-pg all exit 0 |
| 7 | Spec match | pass with accepted gaps | every scenario has a passing test; two error-translation gaps listed above |
| 8 | Hygiene | pass | no secrets or binaries; commits cite ADR-0025/#155 |
