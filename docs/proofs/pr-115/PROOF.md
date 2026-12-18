# Review of PR #115 for #104

Reviewed da2a33e8cc6ab0af8b2baf87026e8f1054291663 on 2026-12-18 UTC against 3562122b6e58955876c339cc02fb87a33c5fa63a. Go 1.27.5, Python 3.9.6 (agent environment 3.14.8), Docker 29.10.2.

| Command | Exit | Passed / failed / skipped | Seconds |
|---|---|---|---|
| make lint | 0 | 1 check / 0 / 0 | <1 |
| make test | 0 | Go 443 / 0 / 28, Python 129 / 0 / 0 | 26 |
| make test-e2e | 0 | 1 package / 0 / 0 | 8 |
| make test-pg | 0 | 68 / 0 / 0 | 2 |
| make test-console | 0 | 65 / 0 / 0 | 1 |
| TestStartRefusesBusyConsolePort in Docker | 0 | 1 / 0 / 0 | 4 including setup |

Go counts include subtests from the JSON run. The 27 database skips passed against isolated Postgres on 55115. The host demo occupied 18088. With jq, lsof and Docker CLI installed, the unchanged Linux test binary passed in its own network namespace. No outstanding skips. No inference required. Logs retain the last 300 lines plus FAIL, SKIP and panic lines.

| Scenario | Given / when / then | Test | Assertion | Result |
|---|---|---|---|---|
| S104-1 | With a separate fake API, successful submission prints the read-only v1 link on loopback port 18088 | TestSubmitBoundedFreshIDs | scripts/console_demo_test.go:132 | Pass |

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, closes only #104, project 2 P10 / ADR-0015 / local-14, matching docs/specs/104-demo-watch-url.md |
| 2 CI | Pass | Six checks including compose-demo. Base CI [passed](https://github.com/tmorais/software-factory/actions/runs/50384869869). |
| 3 Scope | Pass | Submission summary, assertion and spec only |
| 4 Invariants | Pass | Existing startup port reused. No routing, policy, credential or submission changes |
| 5 Decisions | Pass | P10-D06 and ADR-0023 retained. Regenerated decision log unchanged |
| 6 Local | Pass | All suites above, all skips covered |
| 7 Spec | Pass | S104-1 verifies the exact Watch text |
| 8 Hygiene | Pass | P10 and ADR-0023 cited, no secrets or generated files |

## Checks on the reviewed commit

- [work-item](https://github.com/tmorais/software-factory/actions/runs/50385072391/job/155447857126) — SUCCESS
- [go](https://github.com/tmorais/software-factory/actions/runs/50385072539/job/155447858138) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50385072539/job/155447858259) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50385072539/job/155447857615) — SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50385072539/job/155447858320) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50385072539/job/155447858299) — SUCCESS
