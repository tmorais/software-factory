# Review proof for PR #75 · issue #70

Reviewed 5e5b486713e9f4788c4c9a03f1be1d46c27129f8 against merge base 6c01bbee0e91aa526677224f7435ff5d2115ffb0 on 2026-12-17 UTC.
Go 1.27.5 darwin/arm64, Python 3.9.6 (agent venv 3.14.8), Docker 29.10.2.

## Local verification

The detached review tree produced parseable Work Order JSON on stdout for spec 70 with a local feature issue. The command stayed fixed at make verify. Postgres ran on 127.0.0.1 port 55075. Go totals include subtests counted with separate JSON runs. The PG cases also run under unit with Postgres available. Local raw records include pytest JUnit. Committed logs are sanitized and limited to the final 300 lines plus FAIL, SKIP or panic lines.

|Command|Exit|Pass|Fail|Skip|Duration|
|---|---:|---|---:|---:|---:|
|make lint|0|clean|0|0|1s|
|make test|0|409 Go, 116 Python|0|0|24s|
|make test-e2e|0|1|0|0|10s|
|make test-pg|0|68|0|0|4s|

## [Spec trace](../../specs/70-wo-compiler.md)

|Scenario|Given, when, then|Tests and locations|Result|
|---|---|---|---|
|S70-1|Approved feature compiles to validated A2 JSON with clean stdout|TestCompileValidWorkOrder (internal/wocompile/wocompile_test.go:60), TestMakeProducesOnlyWorkOrderJSON (cmd/wocompile/main_test.go:27)|Pass|
|S70-2|Each scenario compiles to an ordered unit with both contract links|TestUnitsFromScenarios (internal/wocompile/wocompile_test.go:73)|Pass|
|S70-3|Compilation fixes make verify and refuses override|TestVerificationCommand (internal/wocompile/wocompile_test.go:83), TestConfigRejectsVerificationOverride (cmd/wocompile/main_test.go:15)|Pass|
|S70-4|Even empty overrides preserve both path sets without duplicates|TestForbiddenPaths (internal/wocompile/wocompile_test.go:87), TestForbiddenPathsAreAdditive (internal/wocompile/wocompile_test.go:260)|Pass|
|S70-5|Class sets budget, lower overrides work, overages and migration fail|TestBudgetByClass (internal/wocompile/wocompile_test.go:105), TestConfiguredBudgetCannotRaiseCap (internal/wocompile/wocompile_test.go:270)|Pass|
|S70-6|Issue and spec yield linked pointer with exact issue number|TestIntentRefAndPointer (internal/wocompile/wocompile_test.go:124)|Pass|
|S70-7|Draft or open questions stop compilation|TestRefusesUnapprovedOrQuestionedSpec (internal/wocompile/wocompile_test.go:136)|Pass|
|S70-8|Missing section, scenarios or clauses fail|TestRefusesMissingScenarios (internal/wocompile/wocompile_test.go:152)|Pass|
|S70-9|Charter blocks over-ceiling plans, A3 bugfix compiles|TestRefusesAutonomyAboveCeiling (internal/wocompile/wocompile_test.go:170)|Pass|
|S70-10|Repeated inputs produce identical bytes without implicit time|TestDeterministic (internal/wocompile/wocompile_test.go:196)|Pass|
|S70-11|Secret values and token shapes stop compilation before output|TestNoSecretsInOutput (internal/wocompile/wocompile_test.go:210), TestSecretsBeforeEscaping (internal/wocompile/wocompile_test.go:279)|Pass|
|S70-12|Missing or ambiguous labels and mismatched issue numbers fail|TestBadIssueInput (internal/wocompile/wocompile_test.go:230), TestIssueFromGHJSON (internal/wocompile/wocompile_test.go:250), TestIssueNumberMismatch (cmd/wocompile/main_test.go:22)|Pass|

## CI on reviewed head

- [go](https://github.com/tmorais/software-factory/actions/runs/50162516867/job/154689017836) passed
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50162516820/job/154689016346) passed
- [egress](https://github.com/tmorais/software-factory/actions/runs/50162516867/job/154689018383) passed
- [agents](https://github.com/tmorais/software-factory/actions/runs/50162516867/job/154689018438) passed
- [images](https://github.com/tmorais/software-factory/actions/runs/50162516867/job/154689018528) passed
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50162516867/job/154689018360) passed

## Merge gates

|Gate|Result|Evidence|
|---|---|---|
|1 Tracking|Pass|main, closes #70 only, P13 ADR-0001 self-hosting, spec path matches project|
|2 Checks|Pass|All checks green on the reviewed SHA|
|3 Scope|Pass|Compiler, CLI, Make target, tests, spec and pointer only|
|4 Invariants|Pass|Existing v0 validation and charter ceilings, mandatory protections and capped budgets retained|
|5 Decisions|Pass|Decision log regeneration clean, no new technology|
|6 Verification|Pass|All four commands and compose-demo green|
|7 Spec|Pass|S70-1 through S70-12 traced to passing tests|
|8 Hygiene|Pass|Pillar or ADR references on authored commits, only synthetic fixtures, no binaries|
