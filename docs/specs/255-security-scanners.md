# Spec 255: pinned security scanners

| Field | Value |
|---|---|
| Issue | #255 |
| Pillar / ADR | P08, P06 / ADR-0029 |
| Status | Approved |

## Problem
A reviewing model cannot reliably know which dependency versions have published vulnerabilities, and its results vary
between runs. P06 lists fast static analysis among the checks and P08 owns supply-chain risk, but no scanner runs.

## Scope
- **In:** `govulncheck`, `gosec`, `pip-audit`, `bandit` and `npm audit` at pinned versions; one CI job `security`;
  `make security`; a committed count baseline for the two static analyzers.
- **Out:** making the job a required check (owner only); triage of existing static analysis findings (tracked outside
  the public repository); secrets scanning; running scanners inside the factory's offline CI container; the golden-task fixtures under `evals/` (test
  data with deliberate defects, outside every scanned path).

## Contract
- `make security [ARGS=--details]` and `make security ARGS=--self-test` run `scripts/security_scan.py`.
- Go code is scanned with the Go toolchain that builds the shipped image (`deploy/docker/factoryd.Dockerfile`).
- `govulncheck` (root and `test/e2e`), `pip-audit` (resolved `agents[local,dev]`) and `npm audit` (`console/`) must
  report **zero** findings. No file can raise that number.
- `gosec` (root module, non-test files) and `bandit` (`agents/src`, `scripts`) must report **exactly** the counts per
  severity in `scripts/security/baseline.json`.
- Python scanners install from `scripts/security/requirements.txt` with `--require-hashes`.
- Exit status: `0` all gates pass, `1` a count differs from what is allowed, `2` a scanner or its setup did not run
  correctly, or the invocation is refused.

## Scenarios

### S255-1: the tree is at its allowed counts
- **Given** every scanner reports its allowed counts
- **When** the scan runs
- **Then** it prints one line per scanner with counts and exits 0
- **Test level:** unit

### S255-2: a new finding fails the scan
- **Given** a scanner reports more findings than allowed, of any severity
- **When** the scan runs
- **Then** it exits 1 and names the scanner and the counts
- **Test level:** unit

### S255-3: a stale baseline fails the scan
- **Given** a static analyzer reports fewer findings than its baseline
- **When** the scan runs
- **Then** it exits 1, so the baseline is lowered in the same change
- **Test level:** unit

### S255-4: a scanner that did not run fails closed
- **Given** a scanner crashes, prints no parseable report, reports load errors, or scanned nothing
- **When** the scan runs
- **Then** it exits 2 and never reports that scanner as passing
- **Test level:** unit

### S255-5: the public log carries no finding details
- **Given** scanner reports that name files, lines, rules and advisories
- **When** the scan runs without `--details`
- **Then** its output holds only scanner names, severities, counts and verdicts
- **Test level:** unit

### S255-6: details are local only
- **Given** `CI` is set
- **When** the scan is asked for `--details`
- **Then** it refuses and exits 2 without printing a report
- **Test level:** unit

### S255-7: the real scanners fail on planted samples
- **Given** unsafe samples written to a temporary directory at run time, one set per scanner
- **When** `--self-test` runs
- **Then** every scanner reports at least one finding and it exits 0; a scanner that reports none makes it exit 1
- **Test level:** CI job `security` (needs network); the verdict logic is unit tested

## Non-functional
- No secrets, no model and no AWS. The job's token is read-only. It uploads no artifact and writes no summary (P08).
- Vulnerability scanners need the network and public vulnerability data, so they stay out of `make verify`.
- A newly published advisory can turn the job red on an unrelated change. That is intended.
- Counts cannot tell apart "one fixed and one added" of the same severity. ADR-0029 records this limit.

## Open questions
None.
