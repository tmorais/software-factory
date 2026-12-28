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

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/selfruntime"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Runner implements playbook.AgentRunner against an HTTP agent and GitHub.
type Runner struct {
	Hybrid        *Hybrid
	Kill          KillSwitch        // checked before every push and before opening a PR; nil fails closed
	AgentURL      string            // e.g. http://agent-upgrader:8080
	Tokens        forge.TokenSource // GitHub credential: contents + pull requests write on the target repo (PAT or App installation)
	GitHubAPI     string            // default https://api.github.com
	AgentToken    string            // bearer token the agent and frontier require (spec 298)
	WorkspaceRoot string            // shared with the agent, e.g. /workspace
	GitRoot       string            // factoryd only, e.g. /var/lib/factory/git
	// RemoteURL maps owner/name to a fetch/push URL. Default https://github.com/<repo>.git.
	RemoteURL func(repo string) string
	HTTP      *http.Client
	Log       *slog.Logger
	// Heartbeat is called every HeartbeatEvery while the activity works. Default activity.RecordHeartbeat.
	Heartbeat      func(ctx context.Context)
	HeartbeatEvery time.Duration
	// Wait sleeps through a GitHub rate limit; nil uses a real timer.
	Wait func(context.Context, time.Duration) error
	// Audit receives agent.push-refused when the pre-push check refuses a change (optional).
	Audit playbook.AuditSink
	// MaxPaths and MaxAddedLines cap the pre-push check; zero means the defaults.
	MaxPaths, MaxAddedLines int
}

var _ playbook.AgentRunner = (*Runner)(nil)

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type agentResponse struct {
	Role        string  `json:"role"`
	WorkOrderID string  `json:"work_order_id"`
	Status      string  `json:"status"`
	CostUSD     float64 `json:"cost_usd"`
	Model       string  `json:"model"`
	Summary     string  `json:"summary"`
	Error       string  `json:"error"`
	Details     string  `json:"details"`

	reviewedTree string
	costKnown    bool // the response carried cost_usd (set by invoke)
}

// charged attaches what this attempt spent to err (spec 66, invariant 4). ar is the zero value
// when the agent never ran or never answered: a missing answer after the call started is an
// unknown spend, a failure before the call is a known zero.
func charged(err error, ar agentResponse, called bool) error {
	if err == nil {
		return nil
	}
	if !called {
		return playbook.WithAttemptCost(err, 0, true)
	}
	return playbook.WithAttemptCost(err, ar.CostUSD, ar.costKnown)
}

// Run makes the change on a fresh tree from the base branch.
func (r *Runner) Run(ctx context.Context, req playbook.AgentRequest) (playbook.AgentResult, error) {
	wo := req.WorkOrder
	link, err := sourceLink(wo)
	if err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	task, err := TaskFor(wo)
	if err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	branch := "factory/" + wo.ID
	if req.Shadow {
		branch = "shadow/" + wo.ID
	}
	stop := r.beat(ctx)
	defer stop()

	g, tree, err := r.prepare(ctx, wo, wo.Target.BaseBranch, branch)
	if err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	ar, err := r.execute(ctx, g, wo, task, tree, branch, req.SpentUSD)
	if err != nil {
		return playbook.AgentResult{}, charged(err, ar, true)
	}
	sha, err := r.commitAndPush(ctx, wo, g, branch, "", fmt.Sprintf("%s: %s (%s)", wo.WorkClass, firstLine(task), wo.ID), ar)
	if err != nil {
		return playbook.AgentResult{}, charged(err, ar, true)
	}
	res := playbook.AgentResult{Branch: branch, HeadSHA: sha, CostUSD: ar.CostUSD, Summary: ar.Summary}
	if req.Shadow { // A0: push to shadow branch, never open a PR
		return res, nil
	}
	if err := r.checkKill(ctx, wo); err != nil {
		return playbook.AgentResult{}, charged(err, ar, true)
	}
	gh := r.gh()
	gh.BeforeResend = func(ctx context.Context) error { return r.checkKill(ctx, wo) }
	res.PRNumber, err = gh.EnsurePR(ctx, wo.Target.Repo, branch, wo.Target.BaseBranch,
		fmt.Sprintf("[factory] %s: %s", wo.WorkClass, firstLine(task)), prBody(wo, ar, link))
	return res, charged(err, ar, true)
}

// AutoFix continues on the agent's branch with the failing checks as the task.
func (r *Runner) AutoFix(ctx context.Context, req playbook.AutoFixRequest) (playbook.AgentResult, error) {
	wo := req.WorkOrder
	if _, err := sourceLink(wo); err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	task, err := TaskFor(wo)
	if err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	fixTask := fmt.Sprintf("The checks failed on your change (auto-fix attempt %d). Failing checks: %s.\n"+
		"Fix the cause without weakening tests. Original task: %s", req.Attempt, strings.Join(req.Checks.Failures, ", "), task)
	if d := strings.TrimSpace(req.Checks.Details); d != "" {
		fixTask += "\n\nCheck output (tail):\n" + truncate(d, 4000)
	}
	stop := r.beat(ctx)
	defer stop()

	g, tree, err := r.prepare(ctx, wo, req.Agent.Branch, req.Agent.Branch)
	if err != nil {
		return playbook.AgentResult{}, charged(err, agentResponse{}, false)
	}
	if expected := req.Checks.HeadSHA; expected != "" {
		actual, err := g.Run(ctx, "rev-parse", "HEAD")
		if err != nil {
			return playbook.AgentResult{}, charged(err, agentResponse{}, false)
		}
		if actual != expected {
			return playbook.AgentResult{}, charged(forge.NonRetryable("HeadMoved", errors.New("branch moved since failing checks")), agentResponse{}, false)
		}
	}
	ar, err := r.execute(ctx, g, wo, fixTask, tree, req.Agent.Branch, req.SpentUSD)
	if err != nil {
		return playbook.AgentResult{}, charged(err, ar, true)
	}
	sha, err := r.commitAndPush(ctx, wo, g, req.Agent.Branch, req.Checks.HeadSHA, fmt.Sprintf("auto-fix %d: %s (%s)", req.Attempt, strings.Join(req.Checks.Failures, ", "), wo.ID), ar)
	if err != nil {
		return playbook.AgentResult{}, charged(err, ar, true)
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
		return "", forge.NonRetryable("EmptyPlan", fmt.Errorf("work order %s has no plan.units: nothing to tell the agent", wo.ID))
	}
	return strings.Join(units, "\n"), nil
}

// prepare gives a fresh work tree for this attempt: fetch `from` and check it out as `branch`.
func (r *Runner) prepare(ctx context.Context, wo workorder.WorkOrder, from, branch string) (forge.Git, string, error) {
	if !safeID.MatchString(wo.ID) {
		return forge.Git{}, "", forge.NonRetryable("BadWorkOrderID", fmt.Errorf("work order id %q is not path-safe", wo.ID))
	}
	tree := filepath.Join(r.WorkspaceRoot, wo.ID)
	gitDir := filepath.Join(r.GitRoot, wo.ID+".git")
	for _, d := range []string{tree, gitDir} {
		if err := os.RemoveAll(d); err != nil {
			return forge.Git{}, "", fmt.Errorf("reset %s: %w", d, err)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return forge.Git{}, "", fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	g := forge.Git{GitDir: gitDir, WorkTree: tree, Tokens: r.Tokens, Remote: r.remote(wo.Target.Repo)}
	if err := g.Init(ctx); err != nil {
		return forge.Git{}, "", err
	}
	if _, err := g.Run(ctx, "fetch", "--quiet", "--depth=50", g.Remote, "+refs/heads/"+from+":refs/remotes/origin/"+from); err != nil {
		return forge.Git{}, "", err
	}
	if _, err := g.Run(ctx, "checkout", "--quiet", "-B", branch, "refs/remotes/origin/"+from); err != nil {
		return forge.Git{}, "", err
	}
	return g, tree, nil
}

func (r *Runner) invoke(ctx context.Context, wo workorder.WorkOrder, task, tree string, spentUSD float64) (agentResponse, error) {
	payload := map[string]any{"work_order": wo, "task": task, "workspace": tree}
	// Admission evidence can go stale: before a self-hosting run spends tokens, ask the agent again
	// which model it will call (spec 159). Drift is not retryable and nothing falls back.
	if strings.EqualFold(wo.Target.Repo, killswitch.DefaultSelfRepo) {
		if err := selfruntime.Verify(ctx, nil, r.AgentURL); err != nil {
			return agentResponse{costKnown: true}, forge.NonRetryable("SelfRuntimeDrift", err)
		}
		payload["remaining_usd"] = max(0, wo.Policy.Budget.MaxUSD-spentUSD)
	}
	return r.call(ctx, r.AgentURL, payload, wo.ID, "")
}

func (r *Runner) call(ctx context.Context, url string, payload map[string]any, id, role string) (agentResponse, error) {
	notSent := agentResponse{costKnown: true} // failed before the agent was called: spent nothing
	body, err := json.Marshal(payload)
	if err != nil {
		return notSent, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(url, "/")+"/invocations", bytes.NewReader(body))
	if err != nil {
		return notSent, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.AgentToken != "" {
		req.Header.Set("Authorization", "Bearer "+r.AgentToken) // spec 298: agent and frontier require it
	}
	// W3C traceparent: the agent's GenAI spans join this trace (no-op unless telemetry is on).
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	resp, err := r.httpClient().Do(req)
	if err != nil {
		return agentResponse{}, fmt.Errorf("agent call: %w", err) // retryable; spend unknown (timeout, crash)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var ar agentResponse
	decodeErr := json.Unmarshal(raw, &ar)
	var probe struct {
		Cost  *float64 `json:"cost_usd"`
		Lower *float64 `json:"cost_lower_bound_usd"`
	}
	ar.costKnown = json.Unmarshal(raw, &probe) == nil && probe.Cost != nil
	wo, _ := payload["work_order"].(workorder.WorkOrder)
	if strings.EqualFold(wo.Target.Repo, killswitch.DefaultSelfRepo) && (resp.StatusCode < 400 || resp.StatusCode >= 500) {
		if probe.Lower != nil {
			ar.costKnown = false
			ar.CostUSD = max(0, *probe.Lower)
		}
		if !ar.costKnown || ar.CostUSD < 0 || decodeErr != nil {
			ar.costKnown = false
			ar.CostUSD = max(0, ar.CostUSD)
			return ar, fmt.Errorf("self-hosted invocation missing complete cost")
		}
	}
	if role != "" && (ar.CostUSD < 0 || decodeErr != nil) {
		return agentResponse{}, forge.NonRetryable("InvalidHybridResponse", fmt.Errorf("invalid %s response", role))
	}
	switch {
	case resp.StatusCode >= 500:
		return ar, fmt.Errorf("agent %d: %s %s", resp.StatusCode, ar.Error, ar.Details) // retryable
	case resp.StatusCode >= 400:
		ar.costKnown = true // rejected before it ran
		return ar, forge.NonRetryable("AgentRejected", fmt.Errorf("agent %d: %s %s", resp.StatusCode, ar.Error, ar.Details))
	}
	if role != "" && (resp.StatusCode != 200 || ar.Role != role || ar.WorkOrderID != id || !ar.costKnown || strings.TrimSpace(ar.Summary) == "") {
		return ar, forge.NonRetryable("InvalidHybridResponse", fmt.Errorf("invalid %s response", role))
	}
	if ar.Status != "completed" {
		return ar, forge.NonRetryable("AgentNotCompleted", fmt.Errorf("agent status %q: nothing pushed", ar.Status))
	}
	ar.costKnown = true // legacy ordinary completion may omit cost
	r.log().InfoContext(ctx, "agent completed", "work_order", id, "role", role, "model", ar.Model, "cost_usd", ar.CostUSD)
	return ar, nil
}

func (r *Runner) screen(ctx context.Context, wo workorder.WorkOrder, g forge.Git, branch string) error {
	// P08, spec 65: forbidden paths and secrets stop here, before anything leaves the machine.
	chk := prePush{forbidden: wo.Policy.ForbiddenPaths, maxPaths: r.MaxPaths, maxAddedLines: r.MaxAddedLines}
	ref, err := chk.check(ctx, g)
	if err != nil {
		return err
	}
	if ref != nil {
		return r.refuse(ctx, wo, branch, ref)
	}
	return nil
}

// commitAndPush stages everything, refuses an empty change or one the pre-push check denies, commits and force-pushes the
// fixed branch (each attempt rebuilds the branch, so force is what makes retries idempotent).
func (r *Runner) commitAndPush(ctx context.Context, wo workorder.WorkOrder, g forge.Git, branch, expected, msg string, ar agentResponse) (string, error) {
	if r.Hybrid == nil {
		if _, err := g.Run(ctx, "add", "--all"); err != nil {
			return "", err
		}
	}
	st, err := g.Run(ctx, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if st == "" {
		return "", forge.NonRetryable("NoChanges", errors.New("agent completed but changed no files"))
	}
	if r.Hybrid == nil {
		if err := r.screen(ctx, wo, g, branch); err != nil {
			return "", err
		}
	}
	if _, err := g.Run(ctx, "commit", "--quiet", "--no-verify", "-m", msg, "-m", truncate(ar.Summary, 4000)); err != nil {
		return "", err
	}
	sha, err := g.Run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if r.Hybrid != nil {
		actual, err := g.Run(ctx, "rev-parse", sha+"^{tree}")
		if err != nil {
			return "", err
		}
		if actual != ar.reviewedTree {
			return "", forge.NonRetryable("ReviewMismatch", errors.New("commit differs from reviewed tree"))
		}
	}
	force := "--force"
	if expected != "" {
		force = "--force-with-lease=refs/heads/" + branch + ":" + expected
	}
	if err := r.checkKill(ctx, wo); err != nil {
		return "", err
	}
	if _, err := g.Run(ctx, "push", "--quiet", force, g.Remote, sha+":refs/heads/"+branch); err != nil {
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

func (r *Runner) gh() forge.GitHub {
	api := r.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	return forge.GitHub{Base: api, Tokens: r.Tokens, HTTP: r.httpClient(), Wait: r.Wait}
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

func (r *Runner) beat(ctx context.Context) func() {
	return forge.Beat(ctx, r.Heartbeat, r.HeartbeatEvery)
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

var sourceSpec = regexp.MustCompile(`^spec:(docs/specs/([1-9][0-9]*)-[a-z0-9][a-z0-9-]*\.md)$`)

// sourceLink checks the compiler's reserved contracts before any side effects (S49-2).
func sourceLink(wo workorder.WorkOrder) (string, error) {
	if !strings.EqualFold(wo.Target.Repo, killswitch.DefaultSelfRepo) {
		return "", nil
	}
	invalid := forge.NonRetryable("InvalidSource", errors.New("expected one local issue and matching spec in plan.contracts"))
	var issue string
	var spec []string
	for _, c := range wo.Plan.Contracts {
		key, _, ok := strings.Cut(c, ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "issue":
			if issue != "" {
				return "", invalid
			}
			issue = c
		case "spec":
			if spec != nil {
				return "", invalid
			}
			spec = sourceSpec.FindStringSubmatch(c)
			if spec == nil {
				return "", invalid
			}
		}
	}
	if spec == nil || issue != "issue:"+killswitch.DefaultSelfRepo+"#"+spec[2] {
		return "", invalid
	}
	return "Closes #" + spec[2] + "\nSpec: " + spec[1], nil
}

func prBody(wo workorder.WorkOrder, ar agentResponse, link string) string {
	// Free-form agent output and verification commands can contain closing directives.
	if link != "" {
		return fmt.Sprintf("%s\n\nOpened by the software factory for Work Order `%s`.\n", link, wo.ID)
	}
	// Local tokens have a nominal price (spec 222); a hybrid Model lists every stage, so its total mixes both.
	note := ""
	if strings.HasPrefix(ar.Model, "ollama/") {
		note = " (nominal local-model price, not money billed)"
	} else if strings.Contains(ar.Model, "ollama/") {
		note = " (includes a nominal local-model cost, not money billed)"
	}
	return fmt.Sprintf("Opened by the software factory.\n\n- Work Order: `%s` (%s, autonomy %s)\n- Model: `%s`, cost $%.4f%s\n- Verification: `%s`\n\n### Agent summary\n%s\n",
		wo.ID, wo.WorkClass, wo.AutonomyLevel, ar.Model, ar.CostUSD, note, wo.Plan.VerificationCommand, truncate(ar.Summary, 8000))
}

// ReportTerminal uses the same installation and repo as the PR creator.
func (r *Runner) ReportTerminal(ctx context.Context, msg playbook.TerminalReport) error {
	body := fmt.Sprintf("Factory Work Order **%s**\n\n    %s", msg.Status, msg.Reason)
	return r.gh().CommentOnce(ctx, msg.Repo, msg.PRNumber, msg.RunID, body)
}
