# Spec 313: CI performance dashboard with a P99 objective

| Field | Value |
|---|---|
| Issue | #313 |
| Pillar / ADR | P11 / ADR-0021, ADR-0030 |
| Status | Implemented |

## Problem
CI time of pull requests went from about 4 to 10 minutes and nothing flagged it (#308). The owner needs a
measure of CI time against an objective, an alert when it is missed, and a proposed fix without asking (P11).
A coordinator note of 2026-12-23 on #313, relaying the owner's chat request, replaces the issue's sample of 100,
minimum of 20, daily schedule and "no agents" line. The owner then accepted the unattended use of their credentials
([ADR-0030](../blueprint/decisions/ADR-0030-unattended-ci-investigator.md)).

## Scope
- **In:** `scripts/ci_performance.py` (stdlib, reads GitHub through `gh api`, writes one offline HTML file), an
  issue or comment on breach with `--act`, one read-only agent that proposes a fix there, `make ci-performance`, an
  hourly launchd template and [install steps](../ci-performance.md).
- **Out:** any change to `.github/workflows`, a new service or dependency, applying a proposal, closing the issue,
  installing the launchd job.

## Contract

**CLI.** `ci_performance.py [--repo owner/name] [--act] [--out FILE] [--cache-dir DIR]`. Defaults:
`tmorais/software-factory`, `.ci-performance/dashboard.html` and `.ci-performance/cache/` under the checkout.
Without `--act` nothing is written to GitHub.

**Exit status.** `0` objective met or insufficient data, `1` breach, `2` could not measure (any failed or
malformed GitHub read, or the dashboard cannot be written). `make` reports any failure as its own status `2`, so
read the status from the script (the launchd job runs it directly).

**Qualifying run.** A run of the `ci` workflow whose **attempt 1** jobs are all `success` or `skipped`, with at
least one not skipped. Later attempts are never read. Its time is run `created_at` to the latest `completed_at`
of a job that was not skipped, so queue time counts. The job that completed then "finished last".

**Objective.** Nearest-rank P99 of the newest 10 qualifying `pull_request` runs is at most 360 s, which with 10
runs is the slowest one. Fewer than 10 is "insufficient data". Pushes to `main` are computed the same way and
reported apart.

**Window.** Runs created at or after `BASELINE` (`2026-12-24T00:02:37Z`, moved by the fix that changes CI).
Per event, the script reads back until it has 10 qualifying runs and has covered the trend span of 14 UTC days
(today included), never past the baseline. Job timings and the last finisher use the objective's sample.

**Cache.** `<cache-dir>/<run id>-1.json`: job name, conclusion and timestamps, written only when every job is
complete. An unreadable entry is fetched again.

**Breach action (`--act`).** The alert issue is an open issue whose body holds the marker
`<!-- ci-performance-objective -->` and whose author is an owner, member or collaborator. If there is none, one is
opened. Otherwise one marked comment is added, unless the issue was opened or a marked comment posted on the same
UTC date. A failed action is reported on stderr and the status stays `1`. A lock in the cache directory keeps two
runs from acting at once.

**Investigator.** After the issue step, unless a proposal comment (`<!-- ci-performance-proposal -->`, trusted
author) exists:
- `git fetch origin main`, then `git archive` of `origin/main` into a temporary directory, removed afterwards.
- `claude -p --restricted --safe-mode --tools Read,Grep,Glob --strict-mcp-config --disable-slash-commands
  --permission-mode dontAsk --permission-prompts none --no-session-persistence --no-chrome --model sonnet
  --max-budget-usd 3 --output-format json`, prompt on stdin, 900 s limit. The environment keeps only `HOME`, `PATH`,
  `USER`, `LANG`, `TMPDIR` and Claude's own login variables.
- The prompt holds the percentiles, and per-job figures for names that the workflow in the export declares.
- The reply is folded to NFKC without invisible characters and redacted (the rules of `scripts/sanitize_proof.py`,
  export paths, mentions, HTML tags and entities). Wording of an approval or decision is removed, since the comment
  carries the owner's name. It is block-quoted, cut at 60 000 characters and posted under a label naming it agent text.
- A failed, unfinished or empty run posts nothing. `<cache-dir>/agent-<issue>.attempts` counts runs; after 3 no
  more are started for that issue.

## Scenarios

### S313-1: percentile
- **Given** a list of run times
- **When** P50, P95 and P99 are computed
- **Then** each is the nearest-rank value, and there is none for an empty list
- **Test level:** unit

### S313-2: qualifying runs
- **Given** successful, failed and unfinished runs, some with skipped jobs
- **When** the sample is built
- **Then** only runs whose attempt-1 jobs are all success or skipped count, a skipped job does not set the time,
  and time starts at run creation
- **Test level:** unit

### S313-3: rerun attempts
- **Given** a run with more than one attempt
- **When** it is measured
- **Then** only attempt 1 decides whether it qualifies and how long it took
- **Test level:** unit

### S313-4: baseline and window
- **Given** runs older than `BASELINE`, more than 10 qualifying runs, and a cache
- **When** the sample is built
- **Then** older runs are dropped, only the needed jobs are fetched, the newest 10 are judged, and a second run
  reads finished jobs from the cache
- **Test level:** unit

### S313-5: insufficient data
- **Given** fewer than 10 qualifying pull request runs, however slow
- **When** the script runs with `--act`
- **Then** the result is "insufficient data", exit status `0`, and nothing is written to GitHub
- **Test level:** unit

### S313-6: breach, met and `main`
- **Given** 10 or more qualifying runs
- **When** the script runs
- **Then** it exits `1` if their P99 is over 360 s and `0` if at most 360 s, writes the dashboard both times, and
  push runs do not change the result
- **Test level:** unit

### S313-7: one issue
- **Given** a breach and `--act`
- **When** the script runs
- **Then** it opens one issue naming the job that finished last most often with the numbers, or uses the open
  one, ignoring a marked issue opened by an outsider
- **Test level:** unit

### S313-8: one comment a day
- **Given** an open alert issue
- **When** the script runs several times
- **Then** at most one comment is added per UTC date, and none on the date the issue was opened
- **Test level:** unit

### S313-9: API failure
- **Given** a GitHub read that fails or returns unexpected data
- **When** the script runs with `--act`
- **Then** it exits `2`, writes nothing to GitHub and no dashboard; a failed write on breach still exits `1`
- **Test level:** unit

### S313-10: offline, safe dashboard
- **Given** job names holding HTML and Markdown
- **When** the dashboard and the issue text are written
- **Then** the HTML is one file with no external references and no script, with a table beside each chart, light
  and dark colours, every API value escaped, and names in the issue cannot mention or break out of a code span
- **Test level:** unit

### S313-11: hourly job
- **Given** the make target and the launchd template
- **When** they are read
- **Then** the make target never passes `--act`, the template is a valid plist that runs the script with `--act`
  every hour after moving its checkout to `origin/main` (not running if that fails), and it holds placeholders instead
  of local paths
- **Test level:** unit

### S313-12: one proposal per issue
- **Given** a breach and `--act`
- **When** the script runs repeatedly
- **Then** one agent runs and one proposal is posted; none runs while the issue has a proposal from a trusted
  author, or without `--act`
- **Test level:** unit

### S313-13: agent limits
- **Given** the agent command and the export
- **When** they are built
- **Then** the only tools are Read, Grep and Glob, user, project and local settings are ignored, the run has cost
  and time limits and no GitHub token, and the working directory is `origin/main`, not the checkout
- **Test level:** unit

### S313-14: prompt contents
- **Given** runs with hostile branch names, titles and job names
- **When** the prompt is built
- **Then** it holds only numbers and job names declared in the workflow
- **Test level:** unit

### S313-15: redaction
- **Given** a reply holding a token, local paths, an email, a mention and our marker
- **When** it is posted
- **Then** none of them appears in the comment
- **Test level:** unit

### S313-18: agent text cannot pass as the owner's
- **Given** a reply with wording of an owner decision or approval, and job names holding an HTML comment marker
- **When** the comments are posted
- **Then** the whole reply is block-quoted under a label naming it agent text, that wording is removed, and no job name
  forms a comment marker
- **Test level:** unit

### S313-16: failed agent run
- **Given** an agent run that fails, times out or returns nothing
- **When** the script runs again
- **Then** nothing is posted, it is retried at most 3 times per issue, and the status stays `1`
- **Test level:** unit

### S313-17: one actor
- **Given** another run holding the lock
- **When** the script runs with `--act`
- **Then** it writes nothing to GitHub and starts no agent
- **Test level:** unit

## Non-functional
- The first run reads one job list per run in the window; later runs read only new ones. Each `gh` call has a
  60 s timeout.
- Job names are untrusted: escaped in HTML, and reduced to a short code span in issue text. Branch names are not
  read into any output.
- The repository is public: committed files hold no local path or login.

## Open questions
None.
