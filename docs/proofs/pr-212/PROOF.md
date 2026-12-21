# PR #212 · Compiler preflight · #201

Reviewed efe226fca9f9ae265c124774c71bbae17cd3eac0 against b0f9feeb993b53c164fd5c4067e6bb1e5720dff2 on 2026-12-21 UTC.
go version go1.27.5 darwin/arm64, Python 3.9.6, agent Python 3.14.8, Docker version 29.10.2, build 57d3ebd.

The compiler checks the five main push jobs and applicable kill flags before writing a pointer or emitting JSON. The red-main Make test requires zero stdout bytes and the failed job name. Tests replace gh and curl through PATH. No live factory or inference run was requested or performed. The check names must follow future CI job renames.

## Local results

| Command | Exit | Passed | Failed | Skipped | Seconds |
|---|---|---|---|---|---|
| make lint | 0 | go vet clean | 0 | 0 | <1 |
| make test | 0 | 830 Go and 196 Python | 0 | 42 database | 37 |
| make test-e2e | 0 | 4 | 0 | 0 | 8 |
| make test-pg (rv-pg-212, port 55212) | 0 | 112 | 0 | 0 | 2 |
| make test-verify-image | 2 | incomplete | 1 | aborted | 16 |

Separate Go JSON runs include subtests. All 42 skipped names passed in isolated Postgres, following docs/diary/lessons.md and proofs #146 and #108. Logs retain the last 300 lines plus all FAIL, SKIP and panic lines.

## Spec trace

[Compiler spec](../../specs/70-wo-compiler.md). Each row describes the result when compiling the given input.

| Scenario | Given, when compiled, then | Test | Source | Result |
|---|---|---|---|---|
| S70-1 | Valid input produces a valid Work Order | TestCompileValidWorkOrder | internal/wocompile/wocompile_test.go:60 | Pass |
| S70-2 | Scenarios become plan units | TestUnitsFromScenarios | internal/wocompile/wocompile_test.go:73 | Pass |
| S70-3 | Valid input fixes verification to make verify | TestVerificationCommand | internal/wocompile/wocompile_test.go:83 | Pass |
| S70-4 | Guardrail paths stay forbidden | TestForbiddenPaths | internal/wocompile/wocompile_test.go:87 | Pass |
| S70-5 | Class determines budget | TestBudgetByClass | internal/wocompile/wocompile_test.go:105 | Pass |
| S70-6 | Spec yields an intent reference and pointer | TestValidatePointer | internal/wocompile/wocompile_test.go:124 | Pass |
| S70-7 | Unapproved or questioned spec fails | TestRefusesUnapprovedOrQuestionedSpec | internal/wocompile/wocompile_test.go:156 | Pass |
| S70-8 | Missing scenarios fail | TestRefusesMissingScenarios | internal/wocompile/wocompile_test.go:172 | Pass |
| S70-9 | Excess autonomy fails | TestRefusesAutonomyAboveCeiling | internal/wocompile/wocompile_test.go:190 | Pass |
| S70-10 | Identical inputs yield identical bytes | TestDeterministic | internal/wocompile/wocompile_test.go:216 | Pass |
| S70-11 | Secret-bearing inputs fail | TestNoSecretsInOutput | internal/wocompile/wocompile_test.go:230 | Pass |
| S70-12 | Bad issue input fails | TestBadIssueInput | internal/wocompile/wocompile_test.go:250 | Pass |
| S70-13, S49-17, S114-17 | Red main blocks Make output | TestMakeRedMain | cmd/wocompile/main_test.go:41 | Host pass, image fail |
| S70-13, S49-17, S114-17 | Global or self kill, missing or unreadable state blocks compilation | TestPreflightRefusals | cmd/wocompile/main_test.go:79 | Pass |
| S70-13, S70-1 | Green main and clear flags allow JSON | TestMakeProducesOnlyWorkOrderJSON | cmd/wocompile/main_test.go:27 | Pass |

## CI on the reviewed head

- [agents](https://github.com/tmorais/software-factory/actions/runs/50839267823/job/156906783673) pass
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50839267823/job/156906783032) pass
- [egress](https://github.com/tmorais/software-factory/actions/runs/50839267823/job/156906783400) pass
- [go](https://github.com/tmorais/software-factory/actions/runs/50839267823/job/156906783489) pass
- [images](https://github.com/tmorais/software-factory/actions/runs/50839267823/job/156906783558) pass
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50839267874/job/156906783955) pass

## Review gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | Pass | main, #201, P13, ADR-0025, S49-17 and matching project spec |
| 2 CI | Pass | All six checks above passed |
| 3 Scope | Pass | CLI, tests and spec addendum |
| 4 Invariants | Pass | Refusals precede output, existing assertions and verification command preserved |
| 5 Decisions | Pass | Existing gh and curl tools, no policy change |
| 6 Local suite | Fail | Offline image cannot execute cached compiler in TestMakeRedMain |
| 7 Trace | Fail | S70-13 red-main assertion fails in the image |
| 8 Hygiene | Pass | Pillar and ADR cited, no secrets or binaries |
