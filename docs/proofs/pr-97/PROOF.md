# Proof of work: PR #97 (round 2)

- PR #97, closes #93, reviewed SHA 0a0baa52425219bdbddb6516987fb3de1635d26e, merge base 58c9474
- Date (UTC): 2026-12-18
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Logs below are trimmed to their final 300 lines plus any FAIL/SKIP/panic line (full raw logs are kept locally).

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass (gofmt + go vet) |
| make test | 0 | pass: Go all ok, pytest 116 passed |
| make test-e2e | 0 | pass (real in-process Temporal) |
| make test-pg (rv-pg-97, 127.0.0.1:55097) | 0 | pass: 64 PASS lines, 0 SKIP, 0 FAIL |
| go test -v ./scripts | 0 | pass (S93-1..S93-6) |
| live demo (private stack, own state dir) | ok | see below |

## Spec trace (docs/specs/93-console-demo.md)
| Scenario | Summary | Test | File:line | Result |
|---|---|---|---|---|
| S93-1 | A3 order submitted first, SIMULATED | TestSubmitBoundedFreshIDs | scripts/console_demo_test.go:118 | pass |
| S93-2 | decide only demo ids awaiting-human | TestDecideOnlyDemoOrdersAwaitingHuman | :132 | pass |
| S93-3 | unsafe DEMO_API / credential refused (exit 2) | TestRefusesUnsafeTargetOrEnvironmentBeforeSubmitting | :156 | pass |
| S93-4 | bounded repeat, N in 1..4, fresh ids | TestRepeatKeepsPreviousAndStopsAtBound | :193 | pass |
| S93-5 | private DB/Temporal/API plan on loopback | TestPlanIsPrivateAndLoopbackOnly | :215 | pass |
| S93-6 | unverified worker/stack refused | TestRefusesUnverifiedWorkerOrStack | :231 | pass |

## Live run by the reviewer (own state dir, private ports 15432/17233/18233/18013/18080, all free beforehand)
- `make demo-console-start`, then `make demo-console N=2`.
- wo-2026-980001 (A3): audit workorder.started, agent.completed, checks.failed, autofix.pushed, checks.passed,
  risk.scored, gate.decided, gate.green-lane, land.completed, workorder.landed. Rows are in demo `factory_demo` only.
- wo-2026-980002 (A2): gate.human-requested, stayed awaiting-human until `decide ... approve`, then landed.
- `decide wo-2026-000123` refused (not a demo id). `DEMO_API=http://127.0.0.1:8080` refused (shared port).
- After SIGTERM: 0 demo containers, 0 listeners on demo ports, state dir removed. The 12 sf-wave0 containers ran
  throughout and were not touched.

## CI on 0a0baa5
agents, compose-demo, egress, go, images: pass (run https://github.com/tmorais/software-factory/actions/runs/50300918812);
work-item: pass (https://github.com/tmorais/software-factory/actions/runs/50300918793).

## Gates
1. Base/link: pass. Base main, closes #93, project item has Pillar P10, ADR-0015, Step local-14, Spec set.
2. CI: pass. All six checks green.
3. Scope: pass. Only the Makefile, script, test, spec and proof. Round-1 findings (shared DB, shared Temporal, no live run) are fixed.
4. Invariants: pass. No contract, charter, workflow, policy or credential change; the worker runs under `env -i` with fake adapters.
5. Decision hygiene: pass. Images are already used by Compose; no ADR needed.
6. Full local suite: pass (table above).
7. Spec match: pass. All six scenarios have a test and passed.
8. Hygiene: pass. No secrets (throwaway loopback demo DB credential is documented in the spec).
