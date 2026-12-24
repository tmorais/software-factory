# Spec 310: heavy CI jobs skip on proof-only commits

| Field | Value |
|---|---|
| Issue | #310 |
| Pillar / ADR | P06 / ADR-0024 |
| Status | Approved (owner approval on #310, 2026-12-23) |

## Problem
The reviewer's proof commit only adds files under `docs/proofs/`, yet it reruns the whole pull request CI just
before the merge (19 of 60 runs in the last 15 merged pull requests). Heavy jobs may reuse the result of the
commit the proof describes, under the conditions below.

## Scope
- **In:** `go`, `compose-demo`, `images`, `egress` and `security` in `ci.yml` skip their remaining steps on a
  proof-only head; the reviewer instructions accept the parent run as CI evidence for that head.
- **Out:** `agents`, `work-item` and every push to `main` always run in full. `agent-image` stays main-only. No
  change to required checks, token permissions, the local suites, the security review, the factory's CI wait or
  the Lander.

## Contract
`scripts/ci_proof_fastpath.py`, standard library only. Each heavy job has one identical step, `id: proof`, right
after checkout and before the AWS guard, on `pull_request` events only, with `continue-on-error: true` and a 2 minute
timeout. It runs the copy of the script from the base commit of the run, in isolated mode. Every later step of
the job runs only when `steps.proof.outputs.skip != 'true'`. The script writes the literal `skip=true` or
`skip=false` to `GITHUB_OUTPUT` and always exits 0. Any doubt means a full run.

Definitions:
- **Base:** first parent of the checked out merge commit. Its second parent must be the head named in the event.
- **Proof-only commit:** one parent; at least one change; every change adds (mode 100644) or modifies (100644 to
  100644) a `PROOF.md`, `*.log`, `*.xml` or `*.json` file under `docs/proofs/pr-<N>/`, where `N` is the pull
  request number from the event. Renames and copies (as `git diff-tree -M -C` reports them) do not qualify.
- **Parent:** the first commit, walking back from the head, that is not proof-only. At most 20 commits are walked.
- **Required list:** `go`, `agents`, `compose-demo`, `images`, `egress`, `security`. `work-item` is not listed:
  it is a separate workflow that runs in full on every head, so no result of the parent stands in for it
  and none is looked up.

Skip only when all of these hold:
1. The event is a `pull_request` into `main`, and the head is proof-only.
2. The parent contains the base and is not the base.
3. The diff from base to head changes nothing under `.github/` and not the script itself. The script uses nothing
   else from the repository.
4. Every check run on exactly the parent SHA with a name in the required list, all attempts included, is
   `completed` with `success`, from the GitHub Actions app, and in the check suite of a run of
   `.github/workflows/ci.yml` with event `pull_request`, head SHA equal to the parent and this pull request as its
   only pull request. Each name has at least one, and all of them belong to that one run.
5. Both listings (check runs, workflow runs) are read to the end within 10 pages of 100.
6. The head tree has no symlink or submodule entry (mode 120000 or 160000).
7. No event of the pull request has `base` in its name (`base_ref_changed`, `automatic_base_change_succeeded`,
   `automatic_base_change_failed` and any other), and the parent run was created at or after the pull request
   was created. Both times are parsed and need a time zone. The events listing has no total count, so it is
   complete only when an empty page ends it, within the page limit. The base shown in a run's `pull_requests`
   entry is live data and is not used.

**A parent that skipped its own steps.** It cannot be evidence. The parent is by definition not proof-only, so
a run whose head is the parent finds zero trailing proof commits and runs in full. That run may have used
another copy of the script and another base commit than this one, so nothing is assumed about them: items 3
and 7 are checked on every decision.

**Token.** The jobs keep `contents: read`. Verified on this pull request: that token reads all three listings
(check runs, workflow runs, pull request events). GitHub names `issues=read` and `pull_requests=read` as
accepted permissions for the events listing; it is readable because this repository is public. A refused
lookup means the job runs in full.

**Log.** One line: the parent SHA and the run id relied on, or a fixed reason for the full run. File names, commit
text and API answers are never printed.

## Scenarios

### S310-1: proof-only head over a green parent
- **Given** one or more proof-only commits of this pull request on a parent whose required checks all succeeded
- **When** a heavy job decides
- **Then** `skip=true`, and the log names the parent SHA and the run
- **Test level:** unit

### S310-2: anything but own proof files runs in full
- **Given** a head with a code file, a proof file of another pull request, another file type, a rename into
  `docs/proofs/`, a copy, a deletion, a symlink, a submodule, an executable mode, an empty commit or a merge
- **When** a heavy job decides
- **Then** full run
- **Test level:** unit

### S310-3: protected paths
- **Given** a pull request that changes `.github/` or the script anywhere between base and head
- **When** a heavy job decides
- **Then** full run
- **Test level:** unit

### S310-4: moved base and wrong context
- **Given** a base not contained in the parent, a pull request with only proof commits, a checkout whose merge
  commit does not match the event, another base branch or another event
- **When** a heavy job decides
- **Then** full run
- **Test level:** unit

### S310-5: parent checks
- **Given** a required check that is failed, missing, skipped, cancelled, pending, duplicated with a different
  result, from another app, on another SHA, or from a run that is not a `pull_request` run of this `ci.yml` and
  this pull request, or checks spread over more than one run
- **When** a heavy job decides
- **Then** full run
- **Test level:** unit

### S310-6: failed or untrustworthy lookup
- **Given** an API error, a timeout, an unexpected answer, an incomplete listing or an error in the script
- **When** a heavy job decides
- **Then** full run, exit 0, and no untrusted text in the log or output
- **Test level:** unit

### S310-7: workflow wiring
- **Given** `ci.yml`
- **When** a heavy job's decision step is skipped, fails or finds no script at the base
- **Then** every later step still runs; each later step is gated in the five heavy jobs only; `agents` and
  `agent-image` are not gated; permissions are unchanged
- **Test level:** unit

### S310-8: a skipped parent is not evidence
- **Given** a proof-only head whose earlier commits are also proof-only
- **When** a heavy job decides
- **Then** the parent looked up is the first commit that is not proof-only, never a skipped one
- **Test level:** unit

### S310-9: reviewer instructions
- **Given** `.claude/agents/pr-reviewer.md`
- **When** the head is a proof commit
- **Then** CI evidence may come from the parent's run under these conditions; local suites and the security review
  are unchanged
- **Test level:** unit

### S310-10: base change events
- **Given** a pull request whose events name a change to its base, or an events listing that fails, has an
  unexpected shape or does not end within the page limit
- **When** a heavy job decides
- **Then** it runs in full.
- **Test level:** unit

### S310-11: age of the parent run
- **Given** a parent run created before the pull request, or a creation time that is missing or unreadable
- **When** a heavy job decides
- **Then** it runs in full.
- **Test level:** unit

### S310-12: symlinks and submodules
- **Given** a head tree with a symlink or submodule entry anywhere
- **When** a heavy job decides
- **Then** it runs in full.
- **Test level:** unit

### S310-13: limit on proof commits
- **Given** more than 20 trailing proof-only commits
- **When** a heavy job decides
- **Then** it runs in full.
- **Test level:** unit

## Non-functional
- A proof-only head should finish within 2 minutes. This can first be observed on the first proof commit after
  the merge: the pull request that adds this runs in full.
- Each API request has a 10 second timeout; the step has a 2 minute limit.
- No skipped job reads `docs/proofs/`: image build contexts exclude `docs`, no Go or scanner input there, and only
  the file types above are accepted. `agents`, which checks sanitizing, always runs.
- The factory's CI wait (`internal/cicontainer`, `internal/forge`) and the Lander read check conclusions, which
  stay `success`; neither changes.

## Open questions
None.
