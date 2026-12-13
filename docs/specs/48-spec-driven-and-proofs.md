# Spec 48: Proof sanitizer

| Field | Value |
|---|---|
| Issue | #48 |
| Pillar / ADR | P06, P09, P11 / ADR-0024 |
| Status | Implemented |

## Problem
The reviewer agent commits a proof of work (logs, `PROOF.md`) to every PR it approves (ADR-0024). Logs can carry
tokens, credentialed DSNs, home paths and other personal data, so a script must redact them and fail loudly when
it cannot. The script is the one way the reviewer applies the redaction rules in `.claude/agents/pr-reviewer.md`.

## Scope
- **In:** `scripts/sanitize_proof.py`, its redaction rules, in-place and `--check` modes, exit codes.
- **Out:** trimming logs, writing `PROOF.md`, committing the proof (the reviewer agent does those).

## Contract
`python3 scripts/sanitize_proof.py [--check] [--host NAME] <dir>`
- Without `--check`: rewrites every file under `<dir>` in place, then re-scans with an independent residue scan.
- With `--check`: writes nothing; reports anything the redaction would change, plus residue.
- Exit `0` clean, `1` findings (each printed as `file:line: rule`, never the matched text), `2` bad usage.
- Redactions: GitHub tokens, `sk-ant-`/`sk-` keys, `AKIA` keys and PEM private-key blocks become `[REDACTED]`;
  `Authorization`/`Bearer` values and `password|passwd|secret|token|api_key` assignments keep their name and
  redact the value; `scheme://user:pass@host` becomes `scheme://[REDACTED]@host`; `/Users/<name>` and
  `/home/<name>` become `~`; emails become `[email]` except `noreply@anthropic.com` and `noreply@github.com`; the
  machine hostname becomes `[host]`; a run of three or more `NAME=value` lines (an env dump) is removed.

## Scenarios
Each scenario is one use case the system must support. IDs are stable: never renumber, only append. Each scenario
needs at least one test that carries `# spec: S48-<n>` and asserts its Then clause.

### S48-1: tokens, keys and PEM blocks
- **Given** a log with a GitHub token, an `sk-ant-` key, an `sk-` key, an `AKIA` key and a PEM private-key block
- **When** the sanitizer runs
- **Then** each secret is replaced by `[REDACTED]` and the exit code is 0
- **Test level:** unit

### S48-2: auth headers
- **Given** a log with `Authorization: Bearer <value>` and a bare `Bearer <value>`
- **When** the sanitizer runs
- **Then** the header name and scheme stay and the value is `[REDACTED]`
- **Test level:** unit

### S48-3: secret assignments
- **Given** lines assigning `password`, `secret`, `token` or `api_key` (shell, YAML and JSON forms)
- **When** the sanitizer runs
- **Then** the names stay and every value is `[REDACTED]`; names like `max_tokens` are untouched
- **Test level:** unit

### S48-4: credentialed DSNs
- **Given** `postgres://user:pass@host:5432/db`
- **When** the sanitizer runs
- **Then** it reads `postgres://[REDACTED]@host:5432/db`
- **Test level:** unit

### S48-5: home paths
- **Given** paths under `/Users/<name>/` and `/home/<name>/`
- **When** the sanitizer runs
- **Then** the prefix becomes `~` and the rest of the path stays
- **Test level:** unit

### S48-6: emails
- **Given** a person's email and `noreply@anthropic.com`
- **When** the sanitizer runs
- **Then** the person's email becomes `[email]` and the two noreply addresses stay
- **Test level:** unit

### S48-7: hostname
- **Given** the machine hostname (`--host`) in a log line
- **When** the sanitizer runs
- **Then** it becomes `[host]`, in any case, and longer words that merely contain it are untouched
- **Test level:** unit

### S48-8: env dump
- **Given** a block of three or more `NAME=value` lines
- **When** the sanitizer runs
- **Then** the block is replaced by `[env dump removed]`; a single `NAME=value` line is not treated as a dump
- **Test level:** unit

### S48-9: clean pass
- **Given** a directory with nothing to redact
- **When** the sanitizer runs
- **Then** files are byte-identical, it prints `clean`, and the exit code is 0
- **Test level:** unit

### S48-10: residue fails the run
- **Given** text the rules cannot safely redact (a bare `/Users/` and an unterminated PEM header)
- **When** the sanitizer runs
- **Then** the exit code is 1, each finding is printed as `file:line: rule`, and no secret text appears in output
- **Test level:** unit

### S48-11: idempotence
- **Given** a log covering every redaction class
- **When** the sanitizer runs twice
- **Then** the second run changes nothing, and `--check` on the result exits 0
- **Test level:** unit

### S48-12: check mode never writes
- **Given** a dirty directory
- **When** the sanitizer runs with `--check`
- **Then** the exit code is 1, findings are printed, and the files are unchanged; a missing directory exits 2
- **Test level:** unit

## Non-functional
- Python 3.12, stdlib only; no network, no model calls.
- Output never echoes a matched secret.
- A missing or non-directory argument exits 2 so CI cannot pass by checking nothing.

## Open questions
None.
