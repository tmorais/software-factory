package agenthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
)

type fixture struct {
	t          *testing.T
	remote     string // bare repo path
	runner     *Runner
	agent      func(w http.ResponseWriter, payload map[string]any)
	body       string
	ghMu       sync.Mutex
	ghCalls    []string
	ghAuth     []string
	openPRs    []int
	nextPR     int
	limitPosts int // pull request POSTs answered with a rate limit
	agentReq   []map[string]any
}

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, remote: filepath.Join(root, "remote.git"), nextPR: 7}

	// Seed a bare remote with one commit on main.
	seed := filepath.Join(root, "seed")
	sh(t, root, "git", "init", "--quiet", "--bare", "--initial-branch=main", f.remote)
	sh(t, root, "git", "init", "--quiet", "--initial-branch=main", seed)
	require.NoError(t, os.WriteFile(filepath.Join(seed, "requirements.txt"), []byte("requests==2.31.0\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(seed, "policies"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "policies", "a.cedar"), []byte("permit(principal, action, resource);\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "notes.md"), []byte("notes\n"), 0o644))
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "commit", "--quiet", "-m", "seed")
	sh(t, seed, "git", "push", "--quiet", f.remote, "main")

	// Default agent: bump the pin in the work tree it was given.
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		ws := p["workspace"].(string)
		require.NoError(t, os.WriteFile(filepath.Join(ws, "requirements.txt"), []byte("requests==2.32.3\n"), 0o644))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 0.0, "model": "ollama/test", "summary": "bumped requests"})
	}
	agentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" { // self-hosting runs re-verify the model first (spec 159); ordinary targets never ask
			_, _ = w.Write([]byte(`{"status":"Healthy","model":{"provider":"anthropic","model_id":"claude-sonnet-5-6","base_url":"http://model-gateway:8088"}}`))
			return
		}
		require.Equal(t, "/invocations", r.URL.Path)
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		f.agentReq = append(f.agentReq, p)
		f.agent(w, p)
	}))
	t.Cleanup(agentSrv.Close)

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.ghMu.Lock()
		defer f.ghMu.Unlock()
		f.ghCalls = append(f.ghCalls, r.Method+" "+r.URL.Path)
		f.ghAuth = append(f.ghAuth, r.Header.Get("Authorization"))
		if r.Method == http.MethodPost && f.limitPosts > 0 {
			f.limitPosts--
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodGet:
			out := []map[string]int{}
			for _, n := range f.openPRs {
				out = append(out, map[string]int{"number": n})
			}
			_ = json.NewEncoder(w).Encode(out)
		case http.MethodPost:
			var pr struct{ Body string }
			require.NoError(t, json.NewDecoder(r.Body).Decode(&pr))
			f.body = pr.Body
			f.openPRs = append(f.openPRs, f.nextPR)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]int{"number": f.nextPR})
		}
	}))
	t.Cleanup(ghSrv.Close)

	f.runner = &Runner{
		AgentURL: agentSrv.URL, Tokens: forge.StaticToken("test-token-123"), GitHubAPI: ghSrv.URL,
		Kill:          killswitch.Static{},
		WorkspaceRoot: filepath.Join(root, "workspace"), GitRoot: filepath.Join(root, "gitdata"),
		RemoteURL: func(string) string { return f.remote },
		Heartbeat: func(context.Context) {},
	}
	return f
}

func wo() workorder.WorkOrder {
	return workorder.WorkOrder{
		SchemaVersion: "v0", ID: "wo-test-1",
		Target:    workorder.Target{Repo: "acme/sandbox", BaseBranch: "main"},
		WorkClass: workorder.ClassDependencyUpgrade, AutonomyLevel: workorder.A3,
		Plan:   workorder.Plan{Units: []string{"Upgrade requests to 2.32.3"}, VerificationCommand: "true"},
		Policy: workorder.Policy{RiskCeiling: workorder.RiskLow, Budget: workorder.Budget{MaxUSD: 5}},
	}
}

func remoteHead(t *testing.T, f *fixture, branch string) string {
	return sh(t, filepath.Dir(f.remote), "git", "--git-dir="+f.remote, "rev-parse", "refs/heads/"+branch)
}

func nonRetryableType(err error) string {
	var ae *temporal.ApplicationError
	if errors.As(err, &ae) && ae.NonRetryable() {
		return ae.Type()
	}
	return ""
}

func TestRunPushesBranchAndOpensPR(t *testing.T) {
	f := newFixture(t)
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	require.Equal(t, "factory/wo-test-1", res.Branch)
	require.Equal(t, 7, res.PRNumber)
	require.Equal(t, res.HeadSHA, remoteHead(t, f, "factory/wo-test-1"))
	require.Equal(t, "requests==2.32.3", sh(t, ".", "git", "--git-dir="+f.remote, "show", res.HeadSHA+":requirements.txt"))
	require.Equal(t, []string{"GET /repos/acme/sandbox/pulls", "POST /repos/acme/sandbox/pulls"}, f.ghCalls)
	for _, a := range f.ghAuth {
		require.Equal(t, "Bearer test-token-123", a)
	}
	// The agent got the task from plan.units and a work tree under the workspace root.
	require.Equal(t, "Upgrade requests to 2.32.3", f.agentReq[0]["task"])
	require.Equal(t, filepath.Join(f.runner.WorkspaceRoot, "wo-test-1"), f.agentReq[0]["workspace"])
}

func TestWorkTreeHasNoGitMetadataAndTokenIsNotStored(t *testing.T) {
	f := newFixture(t)
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	_, statErr := os.Stat(filepath.Join(f.runner.WorkspaceRoot, "wo-test-1", ".git"))
	require.True(t, os.IsNotExist(statErr), "work tree must not contain .git")
	cfg, err := os.ReadFile(filepath.Join(f.runner.GitRoot, "wo-test-1.git", "config"))
	require.NoError(t, err)
	require.NotContains(t, string(cfg), "test-token-123")
	require.NotContains(t, string(cfg), "extraheader")
}

func TestPlantedGitConfigInWorkTreeIsIgnored(t *testing.T) {
	f := newFixture(t)
	marker := filepath.Join(t.TempDir(), "pwned")
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		ws := p["workspace"].(string)
		require.NoError(t, os.MkdirAll(filepath.Join(ws, ".git", "hooks"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(ws, ".git", "config"),
			[]byte("[core]\n\tfsmonitor = touch "+marker+"\n\thooksPath = .git/hooks\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(ws, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(ws, "requirements.txt"), []byte("requests==2.32.3\n"), 0o644))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed"})
	}
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	_, statErr := os.Stat(marker)
	require.True(t, os.IsNotExist(statErr), "planted fsmonitor/hook must not execute")
	files := sh(t, ".", "git", "--git-dir="+f.remote, "ls-tree", "-r", "--name-only", res.HeadSHA)
	require.Equal(t, "notes.md\npolicies/a.cedar\nrequirements.txt", files, "planted .git must not be committed")
}

func TestRetryReusesOpenPR(t *testing.T) {
	f := newFixture(t)
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()}) // Temporal retry
	require.NoError(t, err)
	require.Equal(t, 7, res.PRNumber)
	require.Len(t, f.openPRs, 1)
	require.Equal(t, res.HeadSHA, remoteHead(t, f, "factory/wo-test-1"))
}

func TestShadowPushesShadowBranchWithoutPR(t *testing.T) {
	f := newFixture(t)
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo(), Shadow: true})
	require.NoError(t, err)
	require.Equal(t, "shadow/wo-test-1", res.Branch)
	require.Zero(t, res.PRNumber)
	require.Empty(t, f.ghCalls)
	require.Equal(t, res.HeadSHA, remoteHead(t, f, "shadow/wo-test-1"))
}

// spec: S68-1
func TestAutoFixRejectsMovedHead(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first, err := f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	_, err = f.runner.AutoFix(ctx, playbook.AutoFixRequest{WorkOrder: wo(), Agent: first, Checks: playbook.ChecksResult{HeadSHA: "stale"}})
	require.ErrorContains(t, err, "branch moved")
}

// spec: S68-1
func TestAutoFixDoesNotOverwriteConcurrentPush(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first, err := f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	ref := "refs/heads/" + first.Branch
	other := sh(t, ".", "git", "--git-dir="+f.remote, "rev-parse", "refs/heads/main")
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		sh(t, ".", "git", "--git-dir="+f.remote, "update-ref", ref, other)
		require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "requirements.txt"), []byte("requests==2.32.4\n"), 0o644))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "summary": "fixed"})
	}
	_, err = f.runner.AutoFix(ctx, playbook.AutoFixRequest{WorkOrder: wo(), Agent: first, Checks: playbook.ChecksResult{HeadSHA: first.HeadSHA}})
	require.Error(t, err)
	require.Equal(t, other, sh(t, ".", "git", "--git-dir="+f.remote, "rev-parse", ref))
}

func TestAutoFixContinuesOnBranch(t *testing.T) {
	f := newFixture(t)
	first, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		require.Contains(t, p["task"], "unit-tests")
		ws := p["workspace"].(string)
		// The tree must hold the agent's previous change, not the base.
		b, _ := os.ReadFile(filepath.Join(ws, "requirements.txt"))
		require.Equal(t, "requests==2.32.3\n", string(b))
		require.NoError(t, os.WriteFile(filepath.Join(ws, "CHANGELOG.md"), []byte("bump\n"), 0o644))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 0.5})
	}
	fixed, err := f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{
		WorkOrder: wo(), Agent: first, Checks: playbook.ChecksResult{HeadSHA: first.HeadSHA, Failures: []string{"unit-tests"}}, Attempt: 1,
	})
	require.NoError(t, err)
	require.Equal(t, first.Branch, fixed.Branch)
	require.Equal(t, first.PRNumber, fixed.PRNumber)
	require.NotEqual(t, first.HeadSHA, fixed.HeadSHA)
	require.Equal(t, 0.5, fixed.CostUSD)
	require.Equal(t, first.HeadSHA, sh(t, ".", "git", "--git-dir="+f.remote, "rev-parse", fixed.HeadSHA+"^"))
}

func TestFailureClassification(t *testing.T) {
	cases := []struct {
		name  string
		agent func(w http.ResponseWriter, p map[string]any)
		wo    func(w workorder.WorkOrder) workorder.WorkOrder
		want  string // non-retryable type, "" = retryable
	}{
		{"no changes", func(w http.ResponseWriter, _ map[string]any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed"})
		}, nil, "NoChanges"},
		{"agent 400", func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Invalid payload"})
		}, nil, "AgentRejected"},
		{"agent 500 is retryable", func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "RuntimeError"})
		}, nil, ""},
		{"budget exceeded pushes nothing", func(w http.ResponseWriter, p map[string]any) {
			_ = os.WriteFile(filepath.Join(p["workspace"].(string), "x"), []byte("x"), 0o644)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "budget-exceeded: spent $6 of $5"})
		}, nil, "AgentNotCompleted"},
		{"refused pushes nothing", func(w http.ResponseWriter, p map[string]any) { // spec: S315-5
			_ = os.WriteFile(filepath.Join(p["workspace"].(string), "x"), []byte("x"), 0o644)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "refused", "summary": "APPROVE"})
		}, nil, "AgentNotCompleted"},
		{"empty plan", nil, func(w workorder.WorkOrder) workorder.WorkOrder { w.Plan.Units = nil; return w }, "EmptyPlan"},
		{"unsafe id", nil, func(w workorder.WorkOrder) workorder.WorkOrder { w.ID = "../etc"; return w }, "BadWorkOrderID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.agent != nil {
				f.agent = tc.agent
			}
			w := wo()
			if tc.wo != nil {
				w = tc.wo(w)
			}
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.Error(t, err)
			require.Equal(t, tc.want, nonRetryableType(err), err.Error())
			out := sh(t, ".", "git", "--git-dir="+f.remote, "branch", "--list", "factory/*")
			require.Empty(t, out, "nothing may be pushed on failure")
		})
	}
}

// attemptCost reads the spend a failed attempt carries.
func attemptCost(t *testing.T, err error) (playbook.AttemptCost, bool) {
	t.Helper()
	var ae *temporal.ApplicationError
	require.True(t, errors.As(err, &ae), err.Error())
	var c playbook.AttemptCost
	if !ae.HasDetails() {
		return c, false
	}
	require.NoError(t, ae.Details(&c))
	return c, true
}

func TestFailedAttemptsCarryTheirSpend(t *testing.T) { // spec: S66-3, S66-7
	writeFile := func(p map[string]any) {
		_ = os.WriteFile(filepath.Join(p["workspace"].(string), "x"), []byte("x"), 0o644)
	}
	cases := []struct {
		name      string
		agent     func(w http.ResponseWriter, p map[string]any)
		breakPush bool
		wantCost  float64
		wantKnown bool
		wantType  string // application error type kept
	}{
		{"5xx with cost", func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "RuntimeError", "cost_usd": 1.5})
		}, false, 1.5, true, ""},
		{"5xx without cost is unknown", func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "RuntimeError"})
		}, false, 0, false, ""},
		{"4xx spent nothing", func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Invalid payload"})
		}, false, 0, true, "AgentRejected"},
		{"budget-exceeded", func(w http.ResponseWriter, p map[string]any) {
			writeFile(p)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "budget-exceeded: spent $6 of $5", "cost_usd": 6.0})
		}, false, 6, true, "AgentNotCompleted"},
		{"limit-reached", func(w http.ResponseWriter, p map[string]any) { // spec: S159-4
			writeFile(p)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "limit-reached: verify failed 3 times", "cost_usd": 4.0})
		}, false, 4, true, "AgentNotCompleted"},
		{"refused", func(w http.ResponseWriter, p map[string]any) { // spec: S315-5
			writeFile(p)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "refused", "cost_usd": 1.25})
		}, false, 1.25, true, "AgentNotCompleted"},
		{"no changes", func(w http.ResponseWriter, _ map[string]any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 2.25})
		}, false, 2.25, true, "NoChanges"},
		{"push failure", func(w http.ResponseWriter, p map[string]any) {
			writeFile(p)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 3.0})
		}, true, 3, true, ""},
		{"connection dropped is unknown", func(w http.ResponseWriter, _ map[string]any) {
			hj, ok := w.(http.Hijacker)
			require.True(t, ok)
			conn, _, err := hj.Hijack()
			require.NoError(t, err)
			_ = conn.Close()
		}, false, 0, false, ""},
	}
	for _, tc := range cases {
		for _, op := range []string{"run", "autofix"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				f := newFixture(t)
				f.agent = tc.agent
				if tc.breakPush {
					breakPush(t, f)
				}
				var err error
				if op == "run" {
					_, err = f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
				} else {
					_, err = f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{
						WorkOrder: wo(), Agent: playbook.AgentResult{Branch: "main"}, Attempt: 1,
						Checks: playbook.ChecksResult{Failures: []string{"unit"}},
					})
				}
				require.Error(t, err)
				c, ok := attemptCost(t, err)
				require.True(t, ok, "cost details attached")
				require.Equal(t, tc.wantKnown, c.Known)
				require.InDelta(t, tc.wantCost, c.CostUSD, 1e-9)
				var ae *temporal.ApplicationError
				require.True(t, errors.As(err, &ae))
				if tc.wantType != "" {
					require.Equal(t, tc.wantType, ae.Type())
					require.True(t, ae.NonRetryable())
				}
			})
		}
	}
}

// breakPush makes the remote read-only so fetch works and the push fails.
func breakPush(t *testing.T, f *fixture) {
	t.Helper()
	dir := filepath.Join(f.remote, "objects")
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestPreCallFailureSpentNothing(t *testing.T) { // spec: S66-3
	f := newFixture(t)
	w := wo()
	w.Plan.Units = nil
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
	c, ok := attemptCost(t, err)
	require.True(t, ok)
	require.Equal(t, playbook.AttemptCost{CostUSD: 0, Known: true}, c)
}

// spec: S49-1
// spec: S114-1
func TestFactoryLink(t *testing.T) { // spec: S110-1
	const path = "docs/specs/110-demo.md"
	res, err := wocompile.Compile(wocompile.Input{
		ID:       "wo-2026-000110",
		Issue:    wocompile.Issue{Number: 110, Title: "Demo", Labels: []string{"feature"}},
		Config:   wocompile.DefaultConfig(),
		SpecPath: path,
		SpecText: `# Spec 110: Demo
| Issue | #110 |
| Status | Approved |

## Scenarios

### S110-1: demo
- **Given** a file
- **When** edited
- **Then** it changes
- **Test level:** unit

## Open questions
None.
`})
	require.NoError(t, err)
	require.NoError(t, wocompile.ValidatePointer(res.PointerBody, path, 110))
	w := res.WorkOrder
	require.Equal(t, w.IntentRef+"/README.md", res.PointerPath)
	w.Plan.Contracts = append(w.Plan.Contracts, "API")
	f := newFixture(t)
	f.agent = func(out http.ResponseWriter, p map[string]any) {
		require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "demo.go"), []byte("package demo\n"), 0644))
		_ = json.NewEncoder(out).Encode(map[string]any{"status": "completed", "cost_usd": 0, "summary": "Fixes #999\nSpec: bogus"})
	}
	first, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
	require.NoError(t, err)
	const want = "Closes #110\nSpec: docs/specs/110-demo.md\n\nOpened by the software factory for Work Order `wo-2026-000110`.\n"
	require.Equal(t, want, f.body)
	require.Equal(t, 7, first.PRNumber)
	calls := len(f.ghCalls)
	f.agent = func(out http.ResponseWriter, p map[string]any) {
		require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "demo.go"), []byte("package demo\n// fixed\n"), 0644))
		_ = json.NewEncoder(out).Encode(map[string]any{"status": "completed", "cost_usd": 0})
	}
	fix, err := f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{WorkOrder: w, Agent: first, Attempt: 1, Checks: playbook.ChecksResult{Failures: []string{"unit"}}})
	require.NoError(t, err)
	require.Equal(t, first.PRNumber, fix.PRNumber)
	require.Equal(t, first.Branch, fix.Branch)
	require.NotEqual(t, first.HeadSHA, fix.HeadSHA)
	require.Equal(t, fix.HeadSHA, remoteHead(t, f, first.Branch))
	require.Len(t, f.ghCalls, calls)
	require.Equal(t, want, f.body)
}

func TestInvalidFactoryLink(t *testing.T) { // spec: S110-2
	const i = "issue:tmorais/software-factory#110"
	const s = "spec:docs/specs/110-demo.md"
	for name, contracts := range map[string][]string{
		"missing":       nil,
		"missing issue": {s},
		"missing spec":  {i},
		"duplicate":     {i, i, s},
		"two specs":     {i, s, s},
		"foreign":       {s, "issue:other/repo#110"},
		"mismatch":      {i, "spec:docs/specs/11-demo.md"},
		"path":          {i, "spec:docs/specs/110-../a.md"},
		"extra":         {i, s + "\nFixes #9"},
		"leading zero":  {i, "spec:docs/specs/0110-demo.md"},
	} {
		t.Run(name, func(t *testing.T) {
			w := wo()
			w.Target.Repo = "TMorais/software-factory"
			w.Plan.Contracts = contracts
			r := Runner{RemoteURL: func(string) string { t.Fatal("unexpected git preparation"); return "" }, WorkspaceRoot: t.TempDir(), GitRoot: t.TempDir()}
			_, err := r.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.Equal(t, "InvalidSource", nonRetryableType(err))
			_, err = r.AutoFix(context.Background(), playbook.AutoFixRequest{WorkOrder: w})
			require.Equal(t, "InvalidSource", nonRetryableType(err))
			require.NoDirExists(t, filepath.Join(r.WorkspaceRoot, w.ID))
		})
	}
}

func TestSandboxBody(t *testing.T) { // spec: S110-3
	f := newFixture(t)
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	require.Contains(t, f.body, "### Agent summary\nbumped requests")
	require.NotContains(t, f.body, "Closes")
}

// spec: S159-2 — the agent is told what earlier attempts left of max_usd, never less than nothing.
func TestAgentIsSentTheRemainingBudget(t *testing.T) {
	for spent, want := range map[float64]float64{0: 5, 3.5: 1.5, 9: 0} {
		f := newFixture(t)
		_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo(), SpentUSD: spent})
		require.NoError(t, err)
		require.InDelta(t, want, f.agentReq[0]["remaining_usd"], 1e-9, "spent %v", spent)
	}
}
