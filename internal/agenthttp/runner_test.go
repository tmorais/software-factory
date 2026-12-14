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
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

type fixture struct {
	t        *testing.T
	remote   string // bare repo path
	runner   *Runner
	agent    func(w http.ResponseWriter, payload map[string]any)
	ghMu     sync.Mutex
	ghCalls  []string
	ghAuth   []string
	openPRs  []int
	nextPR   int
	agentReq []map[string]any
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
		switch r.Method {
		case http.MethodGet:
			out := []map[string]int{}
			for _, n := range f.openPRs {
				out = append(out, map[string]int{"number": n})
			}
			_ = json.NewEncoder(w).Encode(out)
		case http.MethodPost:
			f.openPRs = append(f.openPRs, f.nextPR)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]int{"number": f.nextPR})
		}
	}))
	t.Cleanup(ghSrv.Close)

	f.runner = &Runner{
		AgentURL: agentSrv.URL, Tokens: forge.StaticToken("test-token-123"), GitHubAPI: ghSrv.URL,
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
		WorkOrder: wo(), Agent: first, Checks: playbook.ChecksResult{Failures: []string{"unit-tests"}}, Attempt: 1,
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
