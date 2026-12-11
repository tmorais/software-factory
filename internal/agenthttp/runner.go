// Package agenthttp is the local-profile AgentRunner (ADR-0014, local-profile step 3).
//
// For each Work Order it prepares a work tree on the shared workspace volume, calls the
// Strands agent over the AgentCore Runtime contract (POST /invocations), then commits,
// pushes a fixed branch and finds-or-opens the PR. Every step is safe to retry
// (Temporal retries RunAgent/AutoFix).
//
// Trust boundary (P08): the agent writes the work tree and runs verification commands in
// it, so git metadata lives in GitRoot, which only factoryd mounts, and the push token is
// passed per git command, never stored.
package agenthttp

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
	"strings"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Runner implements playbook.AgentRunner against an HTTP agent and GitHub.
type Runner struct {
	AgentURL      string // e.g. http://agent-upgrader:8080
	Token         string // GitHub token: contents + pull requests write on the target repo
	GitHubAPI     string // default https://api.github.com
	WorkspaceRoot string // shared with the agent, e.g. /workspace
	GitRoot       string // factoryd only, e.g. /var/lib/factory/git
	// RemoteURL maps owner/name to a fetch/push URL. Default https://github.com/<repo>.git.
	RemoteURL func(repo string) string
	HTTP      *http.Client
	Log       *slog.Logger
	// Heartbeat is called every HeartbeatEvery while the activity works. Default activity.RecordHeartbeat.
	Heartbeat      func(ctx context.Context)
	HeartbeatEvery time.Duration
}

var _ playbook.AgentRunner = (*Runner)(nil)

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type agentResponse struct {
	WorkOrderID string  `json:"work_order_id"`
	Status      string  `json:"status"`
	CostUSD     float64 `json:"cost_usd"`
	Model       string  `json:"model"`
	Summary     string  `json:"summary"`
	Error       string  `json:"error"`
	Details     string  `json:"details"`
}

// Run makes the change on a fresh tree from the base branch.
func (r *Runner) Run(ctx context.Context, req playbook.AgentRequest) (playbook.AgentResult, error) {
	wo := req.WorkOrder
	task, err := TaskFor(wo)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	branch := "factory/" + wo.ID
	if req.Shadow {
		branch = "shadow/" + wo.ID
	}
	stop := r.beat(ctx)
	defer stop()

	g, tree, err := r.prepare(ctx, wo, wo.Target.BaseBranch, branch)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	ar, err := r.invoke(ctx, wo, task, tree)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	sha, err := r.commitAndPush(ctx, g, branch, fmt.Sprintf("%s: %s (%s)", wo.WorkClass, firstLine(task), wo.ID), ar)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	res := playbook.AgentResult{Branch: branch, HeadSHA: sha, CostUSD: ar.CostUSD, Summary: ar.Summary}
	if req.Shadow { // A0: push to shadow branch, never open a PR
		return res, nil
	}
	res.PRNumber, err = r.gh().ensurePR(ctx, wo.Target.Repo, branch, wo.Target.BaseBranch,
		fmt.Sprintf("[factory] %s: %s", wo.WorkClass, firstLine(task)), prBody(wo, ar))
	return res, err
}

// AutoFix continues on the agent's branch with the failing checks as the task.
func (r *Runner) AutoFix(ctx context.Context, req playbook.AutoFixRequest) (playbook.AgentResult, error) {
	wo := req.WorkOrder
	task, err := TaskFor(wo)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	fixTask := fmt.Sprintf("The checks failed on your change (auto-fix attempt %d). Failing checks: %s.\n"+
		"Fix the cause without weakening tests. Original task: %s", req.Attempt, strings.Join(req.Checks.Failures, ", "), task)
	stop := r.beat(ctx)
	defer stop()

	g, tree, err := r.prepare(ctx, wo, req.Agent.Branch, req.Agent.Branch)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	ar, err := r.invoke(ctx, wo, fixTask, tree)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	sha, err := r.commitAndPush(ctx, g, req.Agent.Branch, fmt.Sprintf("auto-fix %d: %s (%s)", req.Attempt, strings.Join(req.Checks.Failures, ", "), wo.ID), ar)
	if err != nil {
		return playbook.AgentResult{}, err
	}
	res := req.Agent
	res.HeadSHA, res.CostUSD, res.Summary = sha, ar.CostUSD, ar.Summary
	return res, nil
}

// TaskFor builds the agent task from plan.units. The Work Order v0 contract has no task
// field (ADR-0001); an empty plan is a caller error, not something to guess.
func TaskFor(wo workorder.WorkOrder) (string, error) {
	var units []string
	for _, u := range wo.Plan.Units {
		if s := strings.TrimSpace(u); s != "" {
			units = append(units, s)
		}
	}
	if len(units) == 0 {
		return "", nonRetryable("EmptyPlan", fmt.Errorf("work order %s has no plan.units: nothing to tell the agent", wo.ID))
	}
	return strings.Join(units, "\n"), nil
}

// prepare gives a fresh work tree for this attempt: fetch `from` and check it out as `branch`.
func (r *Runner) prepare(ctx context.Context, wo workorder.WorkOrder, from, branch string) (git, string, error) {
	if !safeID.MatchString(wo.ID) {
		return git{}, "", nonRetryable("BadWorkOrderID", fmt.Errorf("work order id %q is not path-safe", wo.ID))
	}
	tree := filepath.Join(r.WorkspaceRoot, wo.ID)
	gitDir := filepath.Join(r.GitRoot, wo.ID+".git")
	for _, d := range []string{tree, gitDir} {
		if err := os.RemoveAll(d); err != nil {
			return git{}, "", fmt.Errorf("reset %s: %w", d, err)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return git{}, "", fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	g := git{gitDir: gitDir, workTree: tree, token: r.Token, remote: r.remote(wo.Target.Repo)}
	if _, err := (git{gitDir: gitDir}).run(ctx, "init", "--quiet", "--bare"); err != nil {
		return git{}, "", err
	}
	if _, err := (git{gitDir: gitDir}).run(ctx, "config", "core.bare", "false"); err != nil {
		return git{}, "", err
	}
	if _, err := g.run(ctx, "fetch", "--quiet", "--depth=50", g.remote, "+refs/heads/"+from+":refs/remotes/origin/"+from); err != nil {
		return git{}, "", err
	}
	if _, err := g.run(ctx, "checkout", "--quiet", "-B", branch, "refs/remotes/origin/"+from); err != nil {
		return git{}, "", err
	}
	return g, tree, nil
}

func (r *Runner) invoke(ctx context.Context, wo workorder.WorkOrder, task, tree string) (agentResponse, error) {
	body, err := json.Marshal(map[string]any{"work_order": wo, "task": task, "workspace": tree})
	if err != nil {
		return agentResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.AgentURL, "/")+"/invocations", bytes.NewReader(body))
	if err != nil {
		return agentResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.httpClient().Do(req)
	if err != nil {
		return agentResponse{}, fmt.Errorf("agent call: %w", err) // retryable
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var ar agentResponse
	_ = json.Unmarshal(raw, &ar)
	switch {
	case resp.StatusCode >= 500:
		return ar, fmt.Errorf("agent %d: %s %s", resp.StatusCode, ar.Error, ar.Details) // retryable
	case resp.StatusCode >= 400:
		return ar, nonRetryable("AgentRejected", fmt.Errorf("agent %d: %s %s", resp.StatusCode, ar.Error, ar.Details))
	}
	if ar.Status != "completed" {
		return ar, nonRetryable("AgentNotCompleted", fmt.Errorf("agent status %q: nothing pushed", ar.Status))
	}
	r.log().InfoContext(ctx, "agent completed", "work_order", wo.ID, "model", ar.Model, "cost_usd", ar.CostUSD)
	return ar, nil
}

// commitAndPush stages everything, refuses an empty change, commits and force-pushes the
// fixed branch (each attempt rebuilds the branch, so force is what makes retries idempotent).
func (r *Runner) commitAndPush(ctx context.Context, g git, branch, msg string, ar agentResponse) (string, error) {
	if _, err := g.run(ctx, "add", "--all"); err != nil {
		return "", err
	}
	st, err := g.run(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if st == "" {
		return "", nonRetryable("NoChanges", errors.New("agent completed but changed no files"))
	}
	if _, err := g.run(ctx, "commit", "--quiet", "--no-verify", "-m", msg, "-m", truncate(ar.Summary, 4000)); err != nil {
		return "", err
	}
	sha, err := g.run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if _, err := g.run(ctx, "push", "--quiet", "--force", g.remote, "HEAD:refs/heads/"+branch); err != nil {
		return "", err
	}
	return sha, nil
}

func (r *Runner) remote(repo string) string {
	if r.RemoteURL != nil {
		return r.RemoteURL(repo)
	}
	return "https://github.com/" + repo + ".git"
}

func (r *Runner) gh() github {
	api := r.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	return github{base: api, token: r.Token, http: r.httpClient()}
}

func (r *Runner) httpClient() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: 40 * time.Minute} // under RunAgent's 45 min StartToClose
}

func (r *Runner) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// beat heartbeats until stopped; RunAgent/AutoFix have a 2-minute HeartbeatTimeout.
func (r *Runner) beat(ctx context.Context) func() {
	hb := r.Heartbeat
	if hb == nil {
		hb = func(ctx context.Context) { activity.RecordHeartbeat(ctx) }
	}
	every := r.HeartbeatEvery
	if every == 0 {
		every = 20 * time.Second
	}
	hb(ctx)
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				hb(ctx)
			}
		}
	}()
	return func() { close(done) }
}

func nonRetryable(typ string, err error) error {
	return temporal.NewNonRetryableApplicationError(err.Error(), typ, err)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return truncate(s, 72)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func prBody(wo workorder.WorkOrder, ar agentResponse) string {
	return fmt.Sprintf("Opened by the software factory.\n\n- Work Order: `%s` (%s, autonomy %s)\n- Model: `%s`, cost $%.4f\n- Verification: `%s`\n\n### Agent summary\n%s\n",
		wo.ID, wo.WorkClass, wo.AutonomyLevel, ar.Model, ar.CostUSD, wo.Plan.VerificationCommand, truncate(ar.Summary, 8000))
}
