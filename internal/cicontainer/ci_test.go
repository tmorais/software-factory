package cicontainer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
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
	// GitHub Actions workflow runs for the head; call is the poll they are read in.
	wfRuns   func(call int) []map[string]string
	wfStatus int // non-zero: the workflow runs request fails with this status
	wfTotal  int // non-zero: total_count, when more runs exist than one page holds
	ghAuth   []string
	limit    func(*http.Request) bool // true: answer with a one-second rate limit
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
		case f.limit != nil && f.limit(r):
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/graphql" && f.lookup != nil:
			f.lookup(w, r)
		case strings.HasSuffix(r.URL.Path, "/actions/workflows"):
			wf := []map[string]string{}
			for i := 0; i < f.workflows; i++ {
				wf = append(wf, map[string]string{"state": "active"})
			}
			wf = append(wf, map[string]string{"state": "disabled_manually"})
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(wf), "workflows": wf})
		case strings.HasSuffix(r.URL.Path, "/actions/runs"):
			if f.wfStatus != 0 {
				w.WriteHeader(f.wfStatus)
				return
			}
			runs := []map[string]string{}
			if f.wfRuns != nil {
				runs = f.wfRuns(f.runCalls + 1)
			}
			out := []map[string]any{}
			for _, run := range pageOf(r, runs) {
				out = append(out, workflowRunJSON(run))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": max(f.wfTotal, len(runs)), "workflow_runs": out})
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			if page := r.URL.Query().Get("page"); page == "" || page == "1" {
				f.runCalls++ // one poll, however many pages it reads
			}
			runs := []map[string]string{}
			if f.runs != nil {
				runs = f.runs(f.runCalls)
			}
			out := []map[string]any{}
			for _, run := range pageOf(r, runs) {
				out = append(out, withSuite(run, "check_suite", func(id int) any { return map[string]int{"id": id} }))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(runs), "check_runs": out})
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

// pageOf returns the requested page, as GitHub slices its listings.
func pageOf(r *http.Request, all []map[string]string) []map[string]string {
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	from := min((max(page, 1)-1)*size, len(all))
	return all[from:min(from+size, len(all))]
}

// withSuite moves the fake's "suite" number into the field the listing carries it in.
func withSuite(run map[string]string, field string, value func(int) any) map[string]any {
	out := map[string]any{}
	for k, v := range run {
		out[k] = v
	}
	if id, err := strconv.Atoi(run["suite"]); err == nil {
		out[field] = value(id)
	}
	return out
}

// workflowRunJSON is a run of the target repository (id 1) unless "head" names another
// repository id or is "null", or "repository" is "none".
func workflowRunJSON(run map[string]string) map[string]any {
	out := withSuite(run, "check_suite_id", func(id int) any { return id })
	delete(out, "repository")
	if run["repository"] != "none" {
		out["repository"] = map[string]any{"id": 1, "full_name": "Acme/Renamed"}
	}
	switch head := run["head"]; head {
	case "null":
		out["head_repository"] = nil
	case "":
		out["head_repository"] = map[string]any{"id": 1, "full_name": "acme/sandbox"}
	default:
		id, _ := strconv.Atoi(head)
		out["head_repository"] = map[string]any{"id": id, "full_name": "acme/sandbox"}
	}
	return out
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

// spec: S230-8
func TestWaitsForEveryWorkflowRunOfTheHead(t *testing.T) {
	run := func(name, status, conclusion string) map[string]string {
		return map[string]string{"name": name, "status": status, "conclusion": conclusion}
	}
	workItem := run("work-item", "completed", "success")
	for _, tc := range []struct {
		name     string
		ciJob    string // conclusion of the go job once the ci run completes; "" = it never does
		ciStatus string // status of the ci run until then
		early    string // conclusion of the one check run listed until then
		passed   bool
		failures []string
	}{
		{"a job fails later", "failure", "pending", "success", false, []string{"gh:go"}},
		{"a job fails after a skipped one", "failure", "in_progress", "skipped", false, []string{"gh:go"}},
		{"the jobs succeed later", "success", "pending", "success", true, nil},
		{"a re-run is queued", "success", "queued", "success", true, nil},
		{"a run never completes", "", "waiting", "success", false, []string{"gh:timeout"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.workflows = 1
			f.ci.ChecksAppearGrace = time.Millisecond // shorter than the wait for the ci run
			if tc.ciJob != "" {
				f.ci.ChecksTimeout = time.Minute
			}
			done := func(call int) bool { return tc.ciJob != "" && call >= 10 }
			f.wfRuns = func(call int) []map[string]string {
				if done(call) {
					ci := run("ci", "completed", tc.ciJob)
					ci["suite"] = "2"
					return []map[string]string{workItem, ci}
				}
				return []map[string]string{workItem, run("ci", tc.ciStatus, "")}
			}
			f.runs = func(call int) []map[string]string {
				if done(call) {
					job := run("go", "completed", tc.ciJob)
					job["suite"] = "2"
					return []map[string]string{workItem, job}
				}
				return []map[string]string{run("work-item", "completed", tc.early)}
			}
			sha := f.commit(t, "requests==2.32.3\n")
			res, err := f.ci.Checks(context.Background(), wo(), sha)
			require.NoError(t, err)
			require.Equal(t, tc.passed, res.Passed)
			require.Equal(t, tc.failures, res.Failures)
		})
	}
}

// spec: S230-8
func TestRunAwaitingApprovalIsNotCompleted(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.wfRuns = func(int) []map[string]string {
		return []map[string]string{{"name": "ci", "status": "completed", "conclusion": "action_required"}}
	}
	f.runs = func(int) []map[string]string {
		return []map[string]string{{"name": "work-item", "status": "completed", "conclusion": "success"}}
	}
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.Equal(t, []string{"gh:timeout"}, res.Failures)
}

// spec: S230-8
func TestRunListedWithinTheAppearGraceIsWaitedFor(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.ci.ChecksAppearGrace, f.ci.ChecksTimeout = 200*time.Millisecond, time.Minute
	workItem := map[string]string{"name": "work-item", "status": "completed", "conclusion": "success"}
	f.wfRuns = func(call int) []map[string]string {
		if call < 3 {
			return []map[string]string{workItem}
		}
		return []map[string]string{workItem, {"name": "ci", "status": "completed", "conclusion": "failure", "suite": "2"}}
	}
	f.runs = func(call int) []map[string]string {
		if call < 3 {
			return []map[string]string{workItem}
		}
		return []map[string]string{workItem, {"name": "go", "status": "completed", "conclusion": "failure", "suite": "2"}}
	}
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	require.NoError(t, err)
	require.Equal(t, []string{"gh:go"}, res.Failures)
}

// spec: S230-8
func TestUnsuccessfulRunWithoutCheckRunsDoesNotPass(t *testing.T) {
	for _, conclusion := range []string{"cancelled", "startup_failure"} {
		t.Run(conclusion, func(t *testing.T) {
			f := newFixture(t)
			f.workflows = 1
			f.wfRuns = func(int) []map[string]string {
				return []map[string]string{{"name": "ci", "status": "completed", "conclusion": conclusion}}
			}
			f.runs = func(int) []map[string]string {
				return []map[string]string{{"name": "work-item", "status": "completed", "conclusion": "success"}}
			}
			sha := f.commit(t, "requests==2.32.3\n")

			res, err := f.ci.Checks(context.Background(), wo(), sha)
			require.NoError(t, err)
			require.False(t, res.Passed)
			require.Equal(t, []string{"gh:ci"}, res.Failures)

			_, err = f.ci.ChecksForUpdate(context.Background(), playbook.LandRequest{WorkOrder: wo(), PRNumber: 7}, sha)
			require.Equal(t, "RequiredChecksUnknown", nonRetryableType(err))
		})
	}
}

// spec: S230-8
func TestUnreadableWorkflowRunsFailClosed(t *testing.T) {
	passing := func(int) []map[string]string {
		return []map[string]string{{"name": "work-item", "status": "completed", "conclusion": "success"}}
	}
	for _, tc := range []struct {
		name          string
		status, total int
		errType       string
	}{
		{"forbidden", http.StatusForbidden, 0, "GitHubClientError"},
		{"server error", http.StatusBadGateway, 0, ""},
		{"fewer runs listed than counted", 0, 101, "ChecksTruncated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.workflows, f.runs, f.wfRuns = 1, passing, passing
			f.wfStatus, f.wfTotal = tc.status, tc.total
			sha := f.commit(t, "requests==2.32.3\n")
			res, err := f.ci.Checks(context.Background(), wo(), sha)
			require.Error(t, err)
			require.False(t, res.Passed)
			require.Equal(t, tc.errType, nonRetryableType(err))
		})
	}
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

// spec: S292-9
func TestRateLimitedRequiredChecksStayRetryable(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.runs = func(int) []map[string]string {
		return []map[string]string{{"name": "docs", "node_id": "n", "status": "completed", "conclusion": "failure"}}
	}
	f.lookup = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusForbidden)
	}
	sha := f.commit(t, "requests==2.32.3\n")
	_, err := f.ci.ChecksForUpdate(context.Background(), playbook.LandRequest{WorkOrder: wo(), PRNumber: 1}, sha)
	info := temporal.GetDefaultFailureConverter().ErrorToFailure(err).GetApplicationFailureInfo()
	require.Equal(t, forge.RateLimitedType, info.GetType(), "%v", err)
	require.False(t, info.GetNonRetryable())
	require.Equal(t, time.Minute, info.GetNextRetryDelay().AsDuration())
}

// A rate-limit wait between the two listings must not let a listing read before the appear grace
// decide the result.
//
// spec: S292-12
func TestRateLimitWaitDoesNotAgeAStaleRunListingPastTheGrace(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.ci.ChecksTimeout = 10 * time.Second
	f.runs = func(int) []map[string]string {
		return []map[string]string{{"name": "docs", "status": "completed", "conclusion": "success"}}
	}
	listings := 0
	f.wfRuns = func(int) []map[string]string {
		if listings++; listings == 1 {
			return nil
		}
		return []map[string]string{{"name": "late", "status": "completed", "conclusion": "cancelled"}}
	}
	limited := false
	f.limit = func(r *http.Request) bool {
		hit := !limited && strings.HasSuffix(r.URL.Path, "/check-runs")
		limited = limited || hit
		return hit
	}
	sha := f.commit(t, "requests==2.32.3\n")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute) // room to wait out Retry-After
	defer cancel()

	res, err := f.ci.Checks(ctx, wo(), sha)
	require.NoError(t, err)
	require.Equal(t, []string{"gh:late"}, res.Failures)
}

// spec: S292-13
func TestRateLimitedListingsStayRetryable(t *testing.T) {
	many := func(n int) []map[string]string {
		var out []map[string]string
		for range n {
			out = append(out, map[string]string{"name": "docs", "status": "completed", "conclusion": "success"})
		}
		return out
	}
	for _, tc := range []struct {
		name, suffix, page string
		updateOnly         bool
	}{
		{name: "workflows", suffix: "/actions/workflows"},
		{name: "workflow runs page 1", suffix: "/actions/runs", page: "1"},
		{name: "workflow runs page 2", suffix: "/actions/runs", page: "2"},
		{name: "check runs page 1", suffix: "/check-runs", page: "1"},
		{name: "check runs page 2", suffix: "/check-runs", page: "2"},
		{name: "required checks", suffix: "/graphql", updateOnly: true},
	} {
		for _, update := range []bool{false, true} {
			if tc.updateOnly && !update {
				continue
			}
			t.Run(fmt.Sprintf("%s update=%t", tc.name, update), func(t *testing.T) {
				f := newFixture(t)
				f.workflows = 1
				f.wfRuns = func(int) []map[string]string { return many(150) }
				f.runs = func(int) []map[string]string {
					return append(many(150), map[string]string{"name": "red", "node_id": "n", "status": "completed", "conclusion": "failure"})
				}
				f.limit = func(r *http.Request) bool {
					return strings.HasSuffix(r.URL.Path, tc.suffix) && (tc.page == "" || r.URL.Query().Get("page") == tc.page)
				}
				sha := f.commit(t, "requests==2.32.3\n")
				var err error
				if update {
					_, err = f.ci.ChecksForUpdate(context.Background(), playbook.LandRequest{WorkOrder: wo(), PRNumber: 1}, sha)
				} else {
					_, err = f.ci.Checks(context.Background(), wo(), sha)
				}
				info := temporal.GetDefaultFailureConverter().ErrorToFailure(err).GetApplicationFailureInfo()
				require.Equal(t, forge.RateLimitedType, info.GetType(), "%v", err)
				require.False(t, info.GetNonRetryable())
				require.Equal(t, time.Second, info.GetNextRetryDelay().AsDuration())
			})
		}
	}
}

// spec: S292-13
func TestBareTooManyRequestsOnRequiredChecksStaysRetryable(t *testing.T) {
	f := newFixture(t)
	f.workflows = 1
	f.runs = func(int) []map[string]string {
		return []map[string]string{{"name": "docs", "node_id": "n", "status": "completed", "conclusion": "failure"}}
	}
	f.lookup = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
	sha := f.commit(t, "requests==2.32.3\n")
	_, err := f.ci.ChecksForUpdate(context.Background(), playbook.LandRequest{WorkOrder: wo(), PRNumber: 1}, sha)
	var he *forge.HTTPError
	require.ErrorAs(t, err, &he)
	require.Empty(t, nonRetryableType(err), "%v", err)
}
