// Package cicontainer is the local-profile CI adapter (ADR-0014 step 5; ADR-0011, P06).
//
// For a head SHA it:
//  1. fetches exactly that commit into a fresh tree on the CI volume (never the agent's
//     workspace, which the agent controlled and may differ from what was pushed),
//  2. asks the ci-runner container to run the Work Order's verification_command there
//     (same code path as the agent's verify tool; the command is fixed, invariant 7),
//  3. if the repo has GitHub Actions workflows, waits until every workflow run for that SHA
//     has completed, then reads its check runs.
//
// The SHA passes only if local verify passed and every check run concluded
// success/neutral/skipped. A failing check is a result (Passed=false), not an error.
package cicontainer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// CI implements playbook.CI.
type CI struct {
	RunnerURL string            // ci-runner base URL, e.g. http://ci-runner:8080
	Tokens    forge.TokenSource // GitHub credential (fetch + check runs)
	GitHubAPI string
	CIRoot    string // shared with ci-runner only, e.g. /ci
	GitRoot   string // factoryd only
	RemoteURL func(repo string) string
	HTTP      *http.Client
	Log       *slog.Logger

	// GitHub check-run polling. Zero values use the defaults below.
	ChecksAppearGrace time.Duration // how long to wait for runs to show up on a fresh SHA (default 2m)
	ChecksTimeout     time.Duration // overall wait for runs to complete (default 20m)
	PollEvery         time.Duration // default 15s

	Heartbeat      func(context.Context)
	HeartbeatEvery time.Duration
}

var _ playbook.CI = (*CI)(nil)

var (
	safeID  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type runnerResult struct {
	Passed     bool   `json:"passed"`
	ExitCode   *int   `json:"exit_code"`
	TimedOut   bool   `json:"timed_out"`
	OutputTail string `json:"output_tail"`
	Error      string `json:"error"`
	Details    string `json:"details"`
}

// Checks verifies headSHA for wo.
func (c *CI) Checks(ctx context.Context, wo workorder.WorkOrder, headSHA string) (playbook.ChecksResult, error) {
	return c.checks(ctx, wo, headSHA, 0)
}

// ChecksForUpdate limits remote repair evidence to failures required by this PR.
func (c *CI) ChecksForUpdate(ctx context.Context, req playbook.LandRequest, headSHA string) (playbook.ChecksResult, error) {
	if req.PRNumber <= 0 {
		return playbook.ChecksResult{}, forge.NonRetryable("BadPR", fmt.Errorf("invalid update PR number %d", req.PRNumber))
	}
	return c.checks(ctx, req.WorkOrder, headSHA, req.PRNumber)
}

func (c *CI) checks(ctx context.Context, wo workorder.WorkOrder, headSHA string, updatePR int) (playbook.ChecksResult, error) {
	res := playbook.ChecksResult{HeadSHA: headSHA}
	if !safeID.MatchString(wo.ID) {
		return res, forge.NonRetryable("BadWorkOrderID", fmt.Errorf("work order id %q is not path-safe", wo.ID))
	}
	if !fullSHA.MatchString(headSHA) {
		return res, forge.NonRetryable("BadSHA", fmt.Errorf("head sha %q is not a full commit id", headSHA))
	}
	stop := forge.Beat(ctx, c.Heartbeat, c.HeartbeatEvery)
	defer stop()

	tree, err := c.checkout(ctx, wo, headSHA)
	if err != nil {
		return res, err
	}
	rr, err := c.run(ctx, wo, headSHA, tree)
	if err != nil {
		return res, err
	}
	var details []string
	if !rr.Passed {
		name := "verify"
		if rr.TimedOut {
			name = "verify(timeout)"
		}
		res.Failures = append(res.Failures, name)
		details = append(details, fmt.Sprintf("$ %s\n%s", wo.Plan.VerificationCommand, rr.OutputTail))
	}

	// A local failure already authorizes repair. Do not mix optional or
	// pending remote checks into the instructions for that repair.
	if updatePR > 0 && !rr.Passed {
		res.Details = truncate(details[0], 4000)
		return res, nil
	}
	ghFailed, err := c.githubChecks(ctx, wo.Target.Repo, headSHA, !rr.Passed, updatePR)
	if err != nil {
		return res, err
	}
	if len(ghFailed) > 0 {
		res.Failures = append(res.Failures, ghFailed...)
		details = append(details, "GitHub check runs failed: "+strings.Join(ghFailed, ", "))
	}
	res.Passed = len(res.Failures) == 0
	res.Details = truncate(strings.Join(details, "\n\n"), 4000)
	c.log().InfoContext(ctx, "checks", "work_order", wo.ID, "sha", headSHA, "passed", res.Passed, "failures", res.Failures)
	return res, nil
}

// checkout fetches exactly sha into a fresh CI tree. Git metadata stays in GitRoot.
func (c *CI) checkout(ctx context.Context, wo workorder.WorkOrder, sha string) (string, error) {
	tree := filepath.Join(c.CIRoot, wo.ID)
	gitDir := filepath.Join(c.GitRoot, wo.ID+".ci.git")
	for _, d := range []string{tree, gitDir} {
		if err := os.RemoveAll(d); err != nil {
			return "", fmt.Errorf("reset %s: %w", d, err)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	g := forge.Git{GitDir: gitDir, WorkTree: tree, Tokens: c.Tokens, Remote: c.remote(wo.Target.Repo)}
	if err := g.Init(ctx); err != nil {
		return "", err
	}
	if _, err := g.Run(ctx, "fetch", "--quiet", "--depth=1", g.Remote, sha); err != nil {
		return "", err
	}
	if _, err := g.Run(ctx, "checkout", "--quiet", "--detach", sha); err != nil {
		return "", err
	}
	return tree, nil
}

// VerifyTree checks a private snapshot before it has a published commit.
func (c *CI) VerifyTree(ctx context.Context, wo workorder.WorkOrder, treeID, dir string) error {
	rr, err := c.run(ctx, wo, treeID, dir)
	if err != nil {
		return err
	}
	if !rr.Passed || rr.TimedOut || rr.ExitCode == nil || *rr.ExitCode != 0 {
		return forge.NonRetryable("VerificationFailed", fmt.Errorf("verification failed for tree %s", treeID))
	}
	return nil
}

func (c *CI) run(ctx context.Context, wo workorder.WorkOrder, sha, tree string) (runnerResult, error) {
	body, _ := json.Marshal(map[string]any{
		"work_order_id": wo.ID, "head_sha": sha,
		"verification_command": wo.Plan.VerificationCommand, "dir": tree,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.RunnerURL, "/")+"/invocations", bytes.NewReader(body))
	if err != nil {
		return runnerResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return runnerResult{}, fmt.Errorf("ci-runner call: %w", err) // retryable
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var rr runnerResult
	if err := json.Unmarshal(raw, &rr); err != nil {
		return rr, fmt.Errorf("decode ci response: %w", err)
	}
	switch {
	case resp.StatusCode >= 500:
		return rr, fmt.Errorf("ci-runner %d: %s %s", resp.StatusCode, rr.Error, rr.Details)
	case resp.StatusCode >= 400:
		return rr, forge.NonRetryable("CIRejected", fmt.Errorf("ci-runner %d: %s %s", resp.StatusCode, rr.Error, rr.Details))
	}
	return rr, nil
}

// githubChecks returns failed check-run names on sha, or nil when the repo has no active Actions
// workflows. It waits until every one of this repository's workflow runs for the SHA has
// completed, of any event, and every check run too, and never passes before the appear grace has elapsed. Fail closed: if workflows
// exist but no check run appears within the grace period, the SHA is unverified (Actions outage,
// backlog, disabled triggers) and the check errors instead of passing.
// When local verify already failed (quick), it reads the runs once instead of waiting.
func (c *CI) githubChecks(ctx context.Context, repo, sha string, quick bool, updatePR int) ([]string, error) {
	gh := c.gh()
	has, err := gh.HasActiveWorkflows(ctx, repo)
	if err != nil || !has {
		return nil, err
	}
	grace, timeout, every := c.ChecksAppearGrace, c.ChecksTimeout, c.PollEvery
	if grace == 0 {
		grace = 2 * time.Minute
	}
	if timeout == 0 {
		timeout = 20 * time.Minute
	}
	if every == 0 {
		every = 15 * time.Second
	}
	start := time.Now()
	for {
		// Taken before the reads, which can wait out a rate limit: grace and timeout are judged only on
		// listings read after they elapsed (spec 292).
		waited := time.Since(start)
		// Workflow runs are read first: once all read completed, the check runs read next include their jobs.
		var workflowRuns []forge.WorkflowRun
		if !quick {
			if workflowRuns, err = gh.WorkflowRuns(ctx, repo, sha); err != nil {
				return nil, err
			}
		}
		runs, err := gh.CheckRuns(ctx, repo, sha)
		if err != nil {
			return nil, err
		}
		if quick {
			_, failed := forge.Summarize(runs) // completed failures only; the SHA already failed locally
			return failed, nil
		}
		pending := slices.ContainsFunc(workflowRuns, func(r forge.WorkflowRun) bool { return !r.Finished() })
		done, failed := forge.Summarize(runs)
		if len(runs) == 0 && !pending {
			if waited >= grace {
				return nil, forge.NonRetryable("ChecksNotTriggered", fmt.Errorf(
					"repo %s has active Actions workflows but no check run appeared on %s within %s", repo, sha, grace))
			}
		} else if done && !pending && waited >= grace {
			// A run can end badly without a check run that shows it (cancelled, startup failure).
			for _, r := range workflowRuns {
				if r.Succeeded() || r.FailureShownBy(runs) {
					continue
				}
				if updatePR > 0 {
					return nil, forge.NonRetryable("RequiredChecksUnknown", fmt.Errorf("workflow %s did not succeed on %s", r.Name, sha))
				}
				failed = append(failed, "gh:"+r.Name)
			}
			if updatePR > 0 && len(failed) > 0 {
				required, err := gh.RequiredFailures(ctx, updatePR, sha, runs)
				var he *forge.HTTPError // a 429 that names no wait is retryable too
				if forge.IsRateLimited(err) || errors.As(err, &he) && he.Status == http.StatusTooManyRequests {
					return nil, err // retryable: not knowing yet is not the same as unknown
				}
				if err != nil {
					return nil, forge.NonRetryable("RequiredChecksUnknown", fmt.Errorf("confirm required checks on %s: %w", sha, err))
				}
				return required, nil
			}
			return failed, nil
		} else if waited >= timeout {
			if updatePR > 0 {
				return nil, forge.NonRetryable("ChecksTimeout", fmt.Errorf("GitHub checks on updated head %s still pending after %s", sha, timeout))
			}
			return []string{"gh:timeout"}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(every):
		}
	}
}

func (c *CI) remote(repo string) string {
	if c.RemoteURL != nil {
		return c.RemoteURL(repo)
	}
	return "https://github.com/" + repo + ".git"
}

func (c *CI) gh() forge.GitHub {
	api := c.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	return forge.GitHub{Base: api, Tokens: c.Tokens, HTTP: c.httpClient()}
}

func (c *CI) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 25 * time.Minute} // above the runner's 20 min verify timeout, under 45 min StartToClose
}

func (c *CI) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:] // keep the tail: errors are usually at the end
}
