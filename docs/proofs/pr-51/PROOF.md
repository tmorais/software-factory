# Proof of work: PR #51 (closes #48)

| Field | Value |
|---|---|
| PR | #51 ADR-0024: spec-driven features, reviewer-run tests, committed proof of work |
| Issue | #48 |
| Reviewed SHA | 7f46c966fe1ebe793f75c0fb7af2fd4ce59923be |
| Merge base | a01fdaa3d034d12038eda7fcfb9e73292634f475 (main) |
| Date (UTC) | 2026-12-13T18:23Z |
| Toolchain | go version go1.27.5 darwin/arm64; Python 3.14.8 (agents venv) and 3.9.6 (system, ran the script); Docker version 29.8.1, build 4a63305 |
| Reviewer | pr-reviewer agent, detached worktree at the reviewed SHA |

Logs in this directory are trimmed: the final 300 lines, plus every FAIL, SKIP or panic line (none occurred). Full raw logs stay local (gitignored `.proofs/`).

## Commands
| Command | Exit | Result | Log |
|---|---|---|---|
| `make lint` | 0 | pass (gofmt/go vet clean) | lint.log |
| `make test` | 0 | pass: Go 15 packages ok, none failed or skipped; Python 77 passed | unit.log |
| `make test-e2e` | 0 | pass: test/e2e ok (2.3s, wall 7.7s) | e2e.log |
| `PG_DSN=... make test-pg` (throwaway postgres:17-alpine) | 0 | pass: 29 PASS lines, 0 FAIL, 0 SKIP | pg.log |
| `pytest agents/tests/test_sanitize_proof.py -v` | 0 | 17 passed | unit-py-sanitizer.log |
| `python3 scripts/sanitize_proof.py --check docs/proofs` (system Python 3.9.6) | 0 | clean | n/a |
| `build_decision_log.py` regenerate | 0 | no diff vs committed decision-log.md | n/a |

## Spec trace (docs/specs/48-spec-driven-and-proofs.md)
All tests in agents/tests/test_sanitize_proof.py; all passed in the run above.

| Scenario | Summary | Test | Line | Result |
|---|---|---|---|---|
| S48-1 | tokens, keys, PEM -> [REDACTED] | test_tokens_keys_and_pem_are_redacted | 47 | pass |
| S48-2 | auth headers keep scheme, redact value | test_auth_headers_keep_scheme_and_redact_value | 53 | pass |
| S48-3 | secret assignments redacted, max_tokens untouched | test_secret_assignments (6 params) | 70 | pass |
| S48-4 | credentialed DSN -> scheme://[REDACTED]@host | test_dsn_credentials | 75 | pass |
| S48-5 | home paths -> ~ | test_home_paths | 81 | pass |
| S48-6 | emails -> [email], noreply kept | test_emails | 87 | pass |
| S48-7 | hostname -> [host], case-insensitive, whole word | test_hostname | 96 | pass |
| S48-8 | env dump removed, single assignment kept | test_env_dump_removed_single_assignment_kept | 102 | pass |
| S48-9 | clean pass leaves bytes identical, prints clean | test_clean_pass_leaves_files_untouched | 109 | pass |
| S48-10 | residue exits 1 with file:line, no secret echoed | test_residue_fails_with_file_and_line_and_no_secret | 122 | pass |
| S48-11 | idempotent, --check clean after | test_idempotent | 132 | pass |
| S48-12 | --check never writes, missing dir exits 2 | test_check_mode_never_writes | 148 | pass |

## CI on the reviewed SHA
| Check | Result | Run |
|---|---|---|
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/49145685678/job/151180681223 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/49145685678/job/151180681261 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/49145685678/job/151180681039 |
| go | pass | https://github.com/tmorais/software-factory/actions/runs/49145685678/job/151180681325 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/49145685678/job/151180681475 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/49145685621/job/151180680870 |

## Gate checklist
1. Base and link: pass. Base main, closes #48 only; item has Pillar P06, ADR ADR-0024, Step process, Spec field set; PR body has Spec line; only docs/proofs change is the PR's own README.
2. CI: pass. All six checks green on the reviewed SHA.
3. Scope: pass. Diff matches the issue scope list and the owner decisions of 2026-12-13 (spec rule, reviewer-run tests, main green, committed sanitized proof). Only the CI step and sanitizer script are additions beyond the list, both named in the owner's scope.
4. Invariants: pass. No Go, contract, charter, policy or workflow.go changes; no credentials (test secrets are assembled from parts).
5. Decision hygiene: pass. ADR-0024 from template with door type and fitness function; decision-log regenerates with no diff.
6. Reviewer-run suite: pass. Table above; guardrail files covered by owner decisions.
7. Spec match: pass. 12/12 scenarios tagged and passing; no behaviour outside the spec. The reviewer definition equals the supplied copy except proof step 5 (runs scripts/sanitize_proof.py), diff-verified. Note: the spec says Python 3.12; the script also runs on system Python 3.9.6 (verified), which is harmless.
8. Hygiene: pass. No secrets or binaries; commit cites P06, P09, P11 and ADR-0024.
