# Independent verification of PR #78

Issue #62 · 2026-12-17 UTC · reviewed `0129295305b57dec80c280dac923e614ef9a2258` · merge base `fc05af625e2bc291ba074ffaa5e16b2365141f5f`

Go 1.27.5, Python 3.14.8 in the test environment (system python3 3.9.6), Docker 29.10.2.
The isolated image uses Go 1.26.12 and Python 3.13.18. Local logs retain all output. Committed command logs are limited to the last 300 lines plus every FAIL, SKIP and panic line and sanitized. All were under the limit.

| Command | Exit | Pass | Fail | Skip | Time |
|---|---:|---:|---:|---:|---:|
| make lint | 0 | 1 target | 0 | 0 | 1s |
| make test | 0 | 369 Go including subtests + 116 Python | 0 | 0 | 19s |
| make test-e2e | 0 | 1 Temporal | 0 | 0 | 8s |
| make test-pg | 0 | 68 with isolated Postgres 17 on port 55078 | 0 | 0 | 2s |
| make test-verify-image | 0 | 2 clean runs and 3 expected refusals | 0 | 0 | 126s |

## Scenario trace

Python cases are in agents/tests/test_make_verify.py. Image cases are in scripts/test-verify-image.sh.

| Scenario | Given / when / then | Test and location | Result |
|---|---|---|---|
| S62-1 | A clean tree passes lint, Go and Python in order. Injecting formatting, Go and Python failures separately stops verify. | test_verify_runs_lint_go_and_python_unit_and_stops_on_failure Python:27 and image:37–71 | PASS |
| S62-2 | In an isolated container, verify succeeds with the Go proxy off. | verify_once image:26–31 | PASS |
| S62-3 | The archive extracted without git metadata passes verify. | verify_once image:27–31 | PASS |
| S62-4 | Expanding verify shows unit checks only, excluding external integration suites. | test_verify_has_no_e2e_postgres_or_docker Python:40 | PASS |
| S62-5 | Two fresh containers produce matching package lists and Python totals. | summary image:73–82 | PASS |
| S62-6 | Inspect base digests and default runner isolation. A non-root image cannot write the root filesystem and still verifies the tree. | test_every_base_image_is_pinned_by_digest Python:48, test_selfhost_image_is_hermetic_and_non_root :57, test_default_ci_runner_service_keeps_tmp_noexec :71, test_default_ci_runner_target_keeps_model_sdks_out :84 and image:33–35 | PASS |
| S62-7 | A tree offers a passing command. The payload command still exits 5. | test_verification_command_comes_from_the_work_order_not_the_tree Python:90 | PASS |

## Review gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Link | PASS | main, closes only #62, project P06 / ADR-0014 / self-hosting, matching spec 62. |
| 2 CI | PASS | Six green checks below, including compose-demo. |
| 3 Scope | PASS | Eight files implement offline verification, tests, opt-in configuration and documentation. |
| 4 Invariants | PASS | No contract, workflow, policy, credentials, cloud adapters or approval changes. CI executes the Work Order command. Default runner keeps its original mount. |
| 5 Decisions | PASS | Existing Go/Python and Docker toolchains under ADR-0014 and ADR-0020. Regenerated decision log identical. |
| 6 Local | PASS | Full local suite and offline image matrix passed. Compose config retains read-only root, internal CI network and all capabilities dropped. |
| 7 Spec | PASS | All seven scenarios traced above. |
| 8 Hygiene | PASS | Feature commits cite P13 or ADRs, merge commits only synchronize main. Diff clean, no binary or secret additions. |

## Reviewed head CI

- [go](https://github.com/tmorais/software-factory/actions/runs/50109939688/job/154503898827) — SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50109939734/job/154503898081) — SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50109939688/job/154503899413) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50109939688/job/154503898657) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50109939688/job/154503898915) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50109939688/job/154503898176) — SUCCESS
