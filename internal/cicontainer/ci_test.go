package cicontainer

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
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/workorder"
)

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

type fixture struct {
	lookup    http.HandlerFunc
	ci        *CI
	remote    string
	seed      string
	runnerFn  func(w http.ResponseWriter, p map[string]any)
	runnerRq  []map[string]any
	mu        sync.Mutex
	workflows int
	runs      func(call int) []map[string]string
	runCalls  int
	ghAuth    []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{remote: filepath.Join(root, "remote.git"), seed: filepath.Join(root, "seed")}
	sh(t, root, "git", "init", "--quiet", "--bare", "--initial-branch=main", f.remote)
	sh(t, f.remote, "git", "config", "uploadpack.allowAnySHA1InWant", "true")
	sh(t, root, "git", "init", "--quiet", "--initial-branch=main", f.seed)
	f.commit(t, "requests==2.31.0\n")

	f.runnerFn = func(w http.ResponseWriter, p map[string]any) {
		b, _ := os.ReadFile(filepath.Join(p["dir"].(string), "requirements.txt"))
		ok := strings.Contains(string(b), "2.32.3")
		_ = json.NewEncoder(w).Encode(map[string]any{"passed": ok, "exit_code": map[bool]int{true: 0, false: 1}[ok], "output_tail": "tail:" + string(b)})
	}
	runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		f.runnerRq = append(f.runnerRq, p)
		f.runnerFn(w, p)
	}))
	t.Cleanup(runner.Close)

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ghAuth = append(f.ghAuth, r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/graphql" && f.lookup != nil:
			f.lookup(w, r)
		case strings.HasSuffix(r.URL.Path, "/actions/workflows"):
			wf := []map[string]string{}
			for i := 0; i < f.workflows; i++ {
				wf = append(wf, map[string]string{"state": "active"})
			}
			wf = append(wf, map[string]string{"state": "disabled_manually"})
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(wf), "workflows": wf})
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			f.runCalls++
			runs := []map[string]string{}
			if f.runs != nil {
				runs = f.runs(f.runCalls)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"check_runs": runs})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)

	f.ci = &CI{
		RunnerURL: runner.URL, Tokens: forge.StaticToken("test-token-123"), GitHubAPI: gh.URL,
		CIRoot: filepath.Join(root, "ci"), GitRoot: filepath.Join(root, "gitdata"),
		RemoteURL:         func(string) string { return f.remote },
		Heartbeat:         func(context.Context) {},
		ChecksAppearGrace: 30 * time.Millisecond, ChecksTimeout: 200 * time.Millisecond, PollEvery: 5 * time.Millisecond,
	}
	return f
}

// commit writes requirements.txt in the seed repo, pushes main, returns the SHA.
func (f *fixture) commit(t *testing.T, content string) string {
	require.NoError(t, os.WriteFile(filepath.Join(f.seed, "requirements.txt"), []byte(content), 0o644))
	sh(t, f.seed, "git", "add", ".")
	sh(t, f.seed, "git", "commit", "--quiet", "--allow-empty", "-m", content)
	sh(t, f.seed, "git", "push", "--quiet", "--force", f.remote, "main")
	return sh(t, f.seed, "git", "rev-parse", "HEAD")
}

func wo() workorder.WorkOrder {
	return workorder.WorkOrder{
		SchemaVersion: "v0", ID: "wo-test-1", Target: workorder.Target{Repo: "acme/sandbox", BaseBranch: "main"},
		Plan: workorder.Plan{VerificationCommand: "grep -q requests==2.32.3 requirements.txt"},
	}
}

func nonRetryableType(err error) string {
	var ae *temporal.ApplicationError
	if errors.As(err, &ae) && ae.NonRetryable() {
		return ae.Type()
	}
	return ""
}

func TestPassesAndSendsWorkOrderCommand(t *testing.T) {
	f := newFixture(t)
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.True(t, res.Passed)
	require.Equal(t, sha, res.HeadSHA)
	require.Equal(t, "grep -q requests==2.32.3 requirements.txt", f.runnerRq[0]["verification_command"])
	require.Equal(t, filepath.Join(f.ci.CIRoot, "wo-test-1"), f.runnerRq[0]["dir"])
}

func TestChecksTheRequestedSHANotTheBranchTip(t *testing.T) {
	f := newFixture(t)
	good := f.commit(t, "requests==2.32.3\n")
	f.commit(t, "requests==2.31.0\n") // branch moved on after the push under test
	res, err := f.ci.Checks(context.Background(), wo(), good)
	require.NoError(t, err)
	require.True(t, res.Passed, "must verify the exact SHA, not main's tip")
}

func TestFailingVerifyIsAResultWithDetails(t *testing.T) {
	f := newFixture(t)
	sha := f.commit(t, "requests==2.31.0\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.False(t, res.Passed)
	require.Equal(t, []string{"verify"}, res.Failures)
	require.Contains(t, res.Details, "tail:requests==2.31.0")
	require.Contains(t, res.Details, "$ grep -q requests==2.32.3")
}

func TestCITreeHasNoGitMetadataAndNoToken(t *testing.T) {
	f := newFixture(t)
	sha := f.commit(t, "requests==2.32.3\n")
	_, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	_, statErr := os.Stat(filepath.Join(f.ci.CIRoot, "wo-test-1", ".git"))
	require.True(t, os.IsNotExist(statErr))
	cfg, err := os.ReadFile(filepath.Join(f.ci.GitRoot, "wo-test-1.ci.git", "config"))
	require.NoError(t, err)
	require.NotContains(t, string(cfg), "test-token-123")
	for _, a := range f.ghAuth {
		require.Equal(t, "Bearer test-token-123", a)
	}
}

func TestRunnerErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{{500, ""}, {400, "CIRejected"}} {
		f := newFixture(t)
		sha := f.commit(t, "requests==2.32.3\n")
		f.runnerFn = func(w http.ResponseWriter, _ map[string]any) {
			w.WriteHeader(tc.code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "x"})
		}
		_, err := f.ci.Checks(context.Background(), wo(), sha)
		require.Error(t, err)
		require.Equal(t, tc.want, nonRetryableType(err))
	}
}

func TestRejectsBadInputs(t *testing.T) {
	f := newFixture(t)
	_, err := f.ci.Checks(context.Background(), wo(), "deadbeef")
	require.Equal(t, "BadSHA", nonRetryableType(err))
	w := wo()
	w.ID = "../x"
	_, err = f.ci.Checks(context.Background(), w, strings.Repeat("a", 40))
	require.Equal(t, "BadWorkOrderID", nonRetryableType(err))
}

func TestGitHubChecks(t *testing.T) {
	completed := func(name, concl string) map[string]string {
		return map[string]string{"name": name, "status": "completed", "conclusion": concl}
	}
	cases := []struct {
		name      string
		workflows int
		runs      func(call int) []map[string]string
		passed    bool
		failures  []string
	}{
		{"no workflows: skipped", 0, nil, true, nil},
		{"in progress then success", 1, func(call int) []map[string]string {
			if call < 3 {
				return []map[string]string{{"name": "ci", "status": "in_progress"}}
			}
			return []map[string]string{completed("ci", "success"), completed("docs", "skipped")}
		}, true, nil},
		// spec: S230-6
		{"agent-image skipped on a PR head", 1, func(int) []map[string]string {
			return []map[string]string{completed("go", "success"), completed("agent-image", "skipped")}
		}, true, nil},
		{"agent-image absent on a PR head", 1, func(int) []map[string]string {
			return []map[string]string{completed("go", "success")}
		}, true, nil},
		{"only skipped runs pass after the grace period", 1, func(int) []map[string]string {
			return []map[string]string{completed("agent-image", "skipped")}
		}, true, nil},
		{"one failure", 1, func(int) []map[string]string {
			return []map[string]string{completed("lint", "success"), completed("unit", "failure")}
		}, false, []string{"gh:unit"}},
		{"never completes", 1, func(int) []map[string]string {
			return []map[string]string{{"name": "ci", "status": "queued"}}
		}, false, []string{"gh:timeout"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.workflows, f.runs = tc.workflows, tc.runs
			sha := f.commit(t, "requests==2.32.3\n")
			res, err := f.ci.Checks(context.Background(), wo(), sha)
			require.NoError(t, err)
			require.Equal(t, tc.passed, res.Passed)
			require.Equal(t, tc.failures, res.Failures)
		})
	}
}

// spec: S230-6
func TestSkippedRunListedBeforeTheOthersDoesNotPass(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.ci.ChecksAppearGrace, f.ci.ChecksTimeout = time.Minute, time.Minute // no poll may outlast the grace
	f.runs = func(call int) []map[string]string {
		skipped := map[string]string{"name": "agent-image", "status": "completed", "conclusion": "skipped"}
		switch call {
		case 1:
			return []map[string]string{skipped}
		case 2:
			return []map[string]string{skipped, {"name": "go", "status": "in_progress"}}
		}
		return []map[string]string{skipped, {"name": "go", "status": "completed", "conclusion": "failure"}}
	}
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.False(t, res.Passed)
	require.Equal(t, []string{"gh:go"}, res.Failures)
}

func TestWorkflowsButNoRunsFailsClosed(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	sha := f.commit(t, "requests==2.32.3\n")
	_, err := f.ci.Checks(context.Background(), wo(), sha)
	require.Equal(t, "ChecksNotTriggered", nonRetryableType(err), "an unverified SHA must not pass")
}

func TestOnlyDisabledWorkflowsSkipGitHub(t *testing.T) {
	f := newFixture(t) // fixture always lists one disabled workflow
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.True(t, res.Passed)
	require.Zero(t, f.runCalls)
}

func TestLocalFailureDoesNotWaitForGitHub(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.runs = func(int) []map[string]string { return []map[string]string{{"name": "ci", "status": "in_progress"}} }
	f.ci.ChecksTimeout = time.Hour
	sha := f.commit(t, "requests==2.31.0\n")
	start := time.Now()
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.False(t, res.Passed)
	require.Equal(t, []string{"verify"}, res.Failures)
	require.Equal(t, 1, f.runCalls)
	require.Less(t, time.Since(start), 5*time.Second)
}

func TestForbiddenNamesMissingPermission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Accepted-GitHub-Permissions", "actions=read")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	f := newFixture(t)
	f.ci.GitHubAPI = srv.URL
	sha := f.commit(t, "requests==2.32.3\n")
	_, err := f.ci.Checks(context.Background(), wo(), sha)
	require.ErrorContains(t, err, "token lacks permission (GitHub accepts: actions=read)")
	require.Equal(t, "GitHubClientError", nonRetryableType(err))
}
