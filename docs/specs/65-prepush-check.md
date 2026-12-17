# Spec 65: Pre-push forbidden-path and secret check in the agent runner

| Field | Value |
|---|---|
| Issue | #65 (sub-issue of #49, cutover exit row 5a) |
| Pillar / ADR | P08 / ADR-0003, ADR-0018, ADR-0024 |
| Status | Approved |

## Problem
Today a change that touches a `forbidden_paths` glob, or that carries a credential, is committed and force-pushed
to the agent branch by `agenthttp.Runner`. The Cedar gate denies it later (`forbidden-paths`), but by then the
branch and any secret are already on GitHub. Invariant 7 and P08 want the denied change to stop before the push.
Self-hosting (`docs/specs/49-self-hosting.md`, row 5a) makes this matter more because the target is this repo.

## Scope
- **In:** a check in `internal/agenthttp` on the staged diff, called after `git add --all` and
  before `commit`/`push`, for both `Run` and `AutoFix`. It refuses (a) any path matching `policy.forbidden_paths`,
  including both sides of a rename and deleted files, and (b) any added line matching a secret rule. It fails the
  attempt non-retryably (`forge.NonRetryable`) and emits one audit event.
- **Out:** the risk scorer and the Cedar gate stay as they are and still re-check the diff at landing (defence in
  depth). Entropy-based secret detection. Scanning commit messages or the agent's summary. Scanning file history
  (the agent starts from a fresh branch off the base, so only the staged change is new).

## Contract
- `agenthttp.Runner.Audit playbook.AuditSink` (optional; nil means no event, the refusal still happens). `factoryd`
  wires the same sink it gives the workflow.
- Error type `PrePushRefused` (non-retryable). The message carries a reason code, never file contents:
  - `forbidden path: <path> matches <pattern>` (one line per path, sorted, at most 20 listed, then `and N more`)
  - `secret pattern <rule> at <path>:<line>` (one line per hit, same limits)
  - `diff too large to scan: <n> files / <m> added lines (caps 2000 / 50000)`
- Audit event: `Type: "agent.push-refused"`, `WorkOrderID`, `Attrs`: `branch`, `kind` (`forbidden-path`,
  `secret` or `too-large`), `findings` (the same `path`, `path:line rule` strings as the error, never the secret).
- Hybrid agents screen before isolated CI and frontier review. Also scan the exact outbound patch for credentials, including deleted lines and headers. Refuse with a rule name only if the patch contains a credential outside the added lines.
- Glob semantics, one function shared with the risk scorer: `rules.MatchForbidden(patterns, path)` runs the scorer's
  lax matcher. Differences, stated:
  - Workspace sandbox (`kit/workspace.py`): `fnmatch.fnmatch(path, pattern) or PurePosixPath(path).match(pattern)`.
    `*` crosses `/` (fnmatch); `**` is the same as `*`; `?` crosses slashes, bracket classes and Unicode are supported. Relative patterns also match trailing path components (`PurePosixPath.match`). The Go lax matcher reproduces this, with one deliberate difference: `**/`
    matches zero or more directories (Python's `fnmatch` needs at least the `/`; so `**/x` also matches `x` in Go).
    Go is never narrower than Python.
  - Cedar gate: it does not match globs. It receives `forbidden_hits` computed by the scorer with this same lax
    matcher, so the runner, the scorer and the gate agree by construction. Matching is case-sensitive everywhere.
- Secret rules (names and shapes agree with `RESIDUE` and `RULES` in `scripts/sanitize_proof.py`; Go regexp, no
  Python import): `github-token` `gh[pousr]_[A-Za-z0-9]{20,}`, `github-pat` `github_pat_[A-Za-z0-9_]{20,}`,
  `anthropic-key` `sk-ant-`, `api-key` `(^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}`, `aws-access-key`
  `AKIA[0-9A-Z]{16}`, `private-key` `BEGIN [A-Z ]*PRIVATE KEY`, `dsn-credentials` `scheme://user:password@` (a
  password must be present). Not carried over: `home-path`, `email`, `hostname` (privacy rules for proofs, not
  credentials), and the generic `secret-assignment`, `bearer`, `auth-header` and `env-dump` (too many false
  positives in source code; the proof sanitizer still catches them). A change to either list updates the other and
  this spec.
- Bounds: the check reads `git diff --cached --numstat` first. Above 2000 changed paths or 50000 added lines it
  does not read the diff and refuses with `too-large` (fail closed; the Work Order is rejected, a human splits it).
  Binary files are not content-scanned (path rules still apply). A single line over 64 KiB is scanned on its first
  64 KiB.

## Scenarios

### S65-1: A forbidden path fails the attempt before any push
- **Given** a Work Order with `forbidden_paths: [".github/**"]` and an agent that edits `.github/workflows/ci.yml`
- **When** the runner commits the attempt
- **Then** `Run` returns a non-retryable `PrePushRefused` error whose text names `.github/workflows/ci.yml` and the
  pattern, and not the file's contents; the remote branch does not exist
- **Test level:** integration (real git, httptest agent)

### S65-2: A staged secret fails the attempt and the reason never contains it
- **Given** an agent that adds a file whose line 3 holds a GitHub token
- **When** the runner commits the attempt
- **Then** the attempt fails non-retryably; the error names `<file>:3` and rule `github-token`; neither the error
  nor the audit event contains the token; nothing is pushed
- **Test level:** integration

### S65-3: A clean change pushes as today
- **Given** an agent that bumps a pin, with forbidden paths that do not match
- **When** the runner commits the attempt
- **Then** the branch is pushed, the PR is opened and no `agent.push-refused` event is emitted
- **Test level:** integration

### S65-4: The same check runs for Auto-Fix
- **Given** a branch already pushed, and an Auto-Fix attempt whose agent touches a forbidden path or adds a secret
- **When** `AutoFix` commits
- **Then** it fails non-retryably the same way and the remote branch head is unchanged
- **Test level:** integration

### S65-5: Glob semantics match the sandbox
- **Given** patterns and paths from the Workspace sandbox's `fnmatch`/`PurePosixPath.match` rules
- **When** the check evaluates them
- **Then** `dir/**`, `dir/*` (crosses `/`), exact names, a slash-less pattern matching a nested file name, and `**/x`
  all match as in the sandbox; the documented `**/` difference is the only one; a non-matching path is not refused
- **Test level:** unit (table)

### S65-6: Renames and deletions of forbidden files are blocked
- **Given** a base commit with `policies/a.cedar`, `forbidden_paths: ["policies/**"]`
- **When** the agent deletes it, or renames it to an allowed path, or renames an allowed file into `policies/`
- **Then** each case is refused naming the forbidden path (both sides of a rename are checked)
- **Test level:** integration (real git)

### S65-7: The check is bounded by the staged diff
- **Given** a staged change over the caps (paths or added lines)
- **When** the runner commits the attempt
- **Then** it refuses with `diff too large to scan`, non-retryably, without reading the diff body; a change at the
  cap is scanned normally; a binary file is not content-scanned
- **Test level:** unit (caps as fields) and integration

### S65-8: The refusal is audited
- **Given** a refused attempt and a runner with an `Audit` sink
- **When** the check fails
- **Then** exactly one `agent.push-refused` event is emitted with the Work Order ID, branch, kind and findings (paths
  and `path:line rule`, no contents); with a nil sink the attempt still fails; a failing sink does not hide the refusal
- **Test level:** unit and integration

### S65-9: Hybrid attempts screen before frontier review
- **Given** an initial or Auto-Fix writer staging a forbidden path or a secret (including a secret in a file name or deleted line)
- **When** the hybrid runner prepares the patch
- **Then** it returns PrePushRefused, logs one sanitized refusal, and never sends the patch to the frontier or pushes a commit.
- **Test level:** integration (git and HTTP fixtures)

## Non-functional
- Redaction (P08): findings carry path, line number and rule name only. The matched text is never logged, returned or
  stored. Credential-shaped filenames are refused with the rule name only.
- Fail closed: any git error while reading the staged diff fails the attempt (retryable, as other git errors are).
- Cost: one `git diff --cached --numstat -z` and one `git diff --cached -U0`, both on the staged change only.

## Open questions
None. (The caps are proposed defaults and are fields on the check, so the owner can change them without a contract change.)
