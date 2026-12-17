# PR #74 · OTel egress checks · issue #60

Reviewed 2026-12-17 UTC at `9cd9f1eaae0cdc8ce277b7fc4d06383ed82776e8` against merge base `88f1a5f69ca69830517e7d67fa1cf002b0c00bda`. Go 1.27.5 darwin/arm64, python3 3.9.6, pytest venv Python 3.14.8, Docker 29.10.2.

## Independent verification

|Command|Exit|Pass / fail / skip|Seconds|
|---|---:|---|---:|
|make lint|0|1 / 0 / 0|1|
|make test|0|369 Go including subtests + 109 Python / 0 / 0|22|
|make test-e2e|0|1 / 0 / 0|8|
|make test-pg|0|68 / 0 / 0|1|
|make up-otel|0|1 / 0 / 0|46|
|EGRESS_CHECK_OTEL=1 make egress-check|0|104 / 0 / 0|49|
|EGRESS_CHECK_OTEL=0 make egress-check|0|85 / 0 / 0|12|

Go counts from an additional JSON run. Used isolated Postgres at 127.0.0.1 port 55074. Compose project rv74 used CI settings FACTORY_AGENT=fake, FACTORY_MODEL_PROVIDER=ollama, FACTORY_MODEL_ID=ci-placeholder and EGRESS_CHECK_SKIP_MODEL=1. This excludes optional positive model connectivity in both modes. Both stacks removed. Logs for the four required commands and both probes retain the final 300 lines and all FAIL, SKIP and panic lines. Full logs including Compose build remain local.

## Spec trace

Spec [60](../../specs/60-egress-check-otel.md). Shell lines refer to scripts/egress-check.sh. Python tests are in agents/tests/test_otel_egress.py.

|ID|Given / when / then|Test and location|Result|
|---|---|---|---|
|S60-1|Running stack, switch flag 0 to 1, telemetry checks appear only at 1|live opt-in lines 207–210, test_otel_probe_completion line 45|Pass|
|S60-2|Jaeger namespace, probe external destinations, four connections denied and three DNS failures|live OTEL_PROBE line 216|Pass|
|S60-3|Collector namespace, same probes, all seven denied|live OTEL_PROBE line 217|Pass|
|S60-4|Inspect containers, no direct publication and relay binds all four ports to loopback|live otel_ports line 180|Pass|
|S60-5|From factoryd, query Jaeger v3 directly with proxy disabled, HTTP 200 required|live wget line 235 and test_otel_probe_completion line 45|Pass|
|S60-6|Inject short output, nonzero exit or redirect, script rejects it|test_otel_probe_completion line 45 and shell line 218. Replayed harness with actual final status block, exit 1 and egress-check FAILED|Pass|

## Gates

|Gate|Result|Evidence|
|---|---|---|
|1 Link|Pass|main, closes #60 only, P08 ADR-0020 local-12, matching spec on project 2 and issue|
|2 CI|Pass|All six checks below on reviewed commit|
|3 Scope|Pass|Only the opt-in shell probes, tests, spec and profile docs changed|
|4 Invariants|Pass|No workflow, credentials, policy, contract, SDK or verification command changes|
|5 Decisions|Pass|Existing ADR-0019 and ADR-0020. Regenerating the decision log produced no diff|
|6 Suite|Pass|All local checks above and compose-demo passed|
|7 Spec|Pass|All six scenarios exercised including negative cases|
|8 Hygiene|Pass|No secrets or binaries. Substantive commits reference ADR-0019 or ADR-0020|

## CI
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50106117661/job/154490388213) · SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50106117682/job/154490389408) · SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50106117682/job/154490389396) · SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50106117682/job/154490388649) · SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50106117682/job/154490389487) · SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50106117682/job/154490389320) · SUCCESS
