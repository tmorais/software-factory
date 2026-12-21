# PR #199 · Pointer validation for #198

Reviewed f805c522c7b73359dbc8efe258f21216e5518f40 against merge base d127e704b77423cfa0bffd80178fb4dc55ab3fd2 on 2026-12-21 UTC. Go 1.27.5 darwin/arm64, Python 3.14.8, Docker 29.10.2.

All eight invalid cases failed with main's wocompile.go overlaid on the new tests and passed on the candidate. Exact field comparisons reject label and destination mismatches, substrings, wrong issue numbers and duplicates. Extra inline links fail outside the title. PointerBody round trips with a link in the title.

|Command|Exit|Passed|Failed|Skipped|Seconds|
|---|---|---|---|---|---|
|make lint|0|go vet clean|0|0|1|
|make test|0|814 Go + 196 Python|0|42 Go|36|
|make test-e2e|0|4|0|0|8|
|make test-pg|0|112|0|0|2|

Go counts include subtests from separate JSON runs. All 42 skipped names passed on isolated Postgres at port 55199. Logs retain the last 300 lines and every FAIL, SKIP or panic line. No live factory or inference run.

## Scenario trace

For each input below the compiler or its pointer validator runs. File locations are relative to internal/wocompile unless marked cmd.

|Scenario|Input and expected result|Test and location|Result|
|---|---|---|---|
|S70-1|Valid spec and issue produce a valid order|TestCompileValidWorkOrder wocompile_test.go:60<br>TestMakeProducesOnlyWorkOrderJSON cmd/wocompile/main_test.go:27|Pass|
|S70-2|Scenarios become plan units|TestUnitsFromScenarios wocompile_test.go:73|Pass|
|S70-3|Verification stays make verify|TestVerificationCommand wocompile_test.go:83|Pass|
|S70-4|Forbidden paths include guardrails|TestForbiddenPaths wocompile_test.go:87<br>TestForbiddenPathsAreAdditive wocompile_test.go:280|Pass|
|S70-5|Budget follows class limits|TestBudgetByClass wocompile_test.go:105<br>TestConfiguredBudgetCannotRaiseCap wocompile_test.go:290|Pass|
|S70-6|Canonical pointer accepted and malformed records refused|TestValidatePointer wocompile_test.go:124<br>TestIntentRefAndPointer wocompile_test.go:144|Pass|
|S70-7|Unapproved or questioned spec refused|TestRefusesUnapprovedOrQuestionedSpec wocompile_test.go:156|Pass|
|S70-8|Missing scenarios refused|TestRefusesMissingScenarios wocompile_test.go:172|Pass|
|S70-9|Excess autonomy refused|TestRefusesAutonomyAboveCeiling wocompile_test.go:190|Pass|
|S70-10|Repeated input gives identical output|TestDeterministic wocompile_test.go:216|Pass|
|S70-11|Sensitive values excluded|TestNoSecretsInOutput wocompile_test.go:230<br>TestSecretsBeforeEscaping wocompile_test.go:299|Pass|
|S70-12|Invalid issue refused|TestBadIssueInput wocompile_test.go:250<br>TestIssueFromGHJSON wocompile_test.go:270<br>TestIssueNumberMismatch cmd/wocompile/main_test.go:22|Pass|

## CI on reviewed head

- [agents](https://github.com/tmorais/software-factory/actions/runs/50789642211/job/156736344004) passed in 37s
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50789642211/job/156736343779) passed in 1m51s
- [egress](https://github.com/tmorais/software-factory/actions/runs/50789642211/job/156736343419) passed in 2m31s
- [go](https://github.com/tmorais/software-factory/actions/runs/50789642211/job/156736343998) passed in 4m41s
- [images](https://github.com/tmorais/software-factory/actions/runs/50789642211/job/156736343671) passed in 1m51s
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50789642246/job/156736343126) passed in 4s

## Gates

|Gate|Result|Evidence|
|---|---|---|
|1 Link|Pass|main, only #198, project 2 P13, ADR-0001 and ADR-0024, M1 #114 B2, matching docs/specs/70-wo-compiler.md|
|2 CI|Pass|All six jobs above including compose-demo|
|3 Scope|Pass|Only validator, shared rendering, tests and S70-6|
|4 Invariants|Pass|No contract, policy, guardrail or workflow changes. Existing assertions retained|
|5 Decisions|Pass|No new technology or reversal. Regenerated decision log clean|
|6 Local|Pass|Four gates above including database coverage|
|7 Spec|Pass|All twelve scenarios traced above|
|8 Hygiene|Pass|P13 commit, clean diff check, no secrets or binaries|
