package cicontainer

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
)

func ghRun(name, conclusion string, extra ...string) map[string]string {
	run := map[string]string{"name": name, "node_id": name, "status": "completed", "conclusion": conclusion}
	for i := 0; i+1 < len(extra); i += 2 {
		run[extra[i]] = extra[i+1]
	}
	return run
}

// foreignRuns returns n runs of another repository that await approval.
func foreignRuns(n int) []map[string]string {
	runs := []map[string]string{}
	for i := range n {
		runs = append(runs, ghRun("fork-"+strconv.Itoa(i), "action_required", "head", "2"))
	}
	return runs
}

// checksOn runs Checks on a head that passes local verify, with fixed listings.
func checksOn(t *testing.T, workflowRuns, checkRuns []map[string]string) (*fixture, string, playbook.ChecksResult, error) {
	t.Helper()
	f := newFixture(t)
	f.workflows = 1
	f.wfRuns = func(int) []map[string]string { return workflowRuns }
	f.runs = func(int) []map[string]string { return checkRuns }
	sha := f.commit(t, "requests==2.32.3\n")
	res, err := f.ci.Checks(context.Background(), wo(), sha)
	return f, sha, res, err
}

// spec: S230-8
func TestCountsOnlyThisRepositorysWorkflowRuns(t *testing.T) {
	workItem := ghRun("work-item", "success")
	for _, tc := range []struct {
		name     string
		runs     []map[string]string
		failures []string
	}{
		{"another repository's run awaiting approval", []map[string]string{workItem, ghRun("ci", "action_required", "head", "2")}, nil},
		{"head repository is null", []map[string]string{workItem, ghRun("ci", "action_required", "head", "null")}, nil},
		{"another repository's failed run", []map[string]string{workItem, ghRun("ci", "startup_failure", "head", "2")}, nil},
		{"own run awaiting approval", []map[string]string{workItem, ghRun("ci", "action_required")}, []string{"gh:timeout"}},
		{"mostly foreign, several pages", append(foreignRuns(230), workItem), nil},
		{"own run on a later page", append(foreignRuns(230), workItem, ghRun("ci", "cancelled")), []string{"gh:ci"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, res, err := checksOn(t, tc.runs, []map[string]string{workItem})
			require.NoError(t, err)
			require.Equal(t, tc.failures, res.Failures)
		})
	}
}

// spec: S230-8
func TestListingsBeyondTheBoundOrUnattributableFailClosed(t *testing.T) {
	workItem := ghRun("work-item", "success")
	passing := []map[string]string{workItem}
	for _, tc := range []struct {
		name            string
		runs, checkRuns []map[string]string
		errType         string
	}{
		{"too many workflow runs", append(foreignRuns(1000), workItem), passing, "ChecksTruncated"},
		{"workflow runs fill every page", append(foreignRuns(999), workItem), passing, "ChecksTruncated"},
		{"too many check runs", passing, foreignRuns(1001), "ChecksTruncated"},
		{"run without a repository", []map[string]string{ghRun("ci", "success", "repository", "none")}, passing, "ChecksRepositoryUnknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, res, err := checksOn(t, tc.runs, tc.checkRuns)
			require.False(t, res.Passed)
			require.Equal(t, tc.errType, nonRetryableType(err), "%v", err)
		})
	}
}

// spec: S230-8
func TestReadsCheckRunsOnLaterPages(t *testing.T) {
	checks := []map[string]string{}
	for i := range 120 {
		checks = append(checks, ghRun("job-"+strconv.Itoa(i), "success"))
	}
	_, _, res, err := checksOn(t, nil, append(checks, ghRun("late", "failure")))
	require.NoError(t, err)
	require.Equal(t, []string{"gh:late"}, res.Failures)
}

// spec: S230-8
func TestRunThatDidNotSucceedWithAnOptionalFailure(t *testing.T) {
	lint := ghRun("lint", "failure", "suite", "1") // optional
	workItem := ghRun("work-item", "success", "suite", "2")
	for _, tc := range []struct {
		name     string
		runs     []map[string]string
		checks   []map[string]string
		failures []string // normal path
		updates  bool     // the update path passes: only optional checks failed
	}{
		{"failure shown by its own check", []map[string]string{ghRun("style", "failure", "suite", "1")},
			[]map[string]string{lint, workItem}, []string{"gh:lint"}, true},
		{"cancelled without a check run", []map[string]string{ghRun("style", "failure", "suite", "1"), ghRun("ci", "cancelled", "suite", "3")},
			[]map[string]string{lint, workItem}, []string{"gh:lint", "gh:ci"}, false},
		{"startup failure without a check run", []map[string]string{ghRun("style", "failure", "suite", "1"), ghRun("ci", "startup_failure", "suite", "3")},
			[]map[string]string{lint, workItem}, []string{"gh:lint", "gh:ci"}, false},
		{"failed with only passing checks of its own", []map[string]string{ghRun("style", "failure", "suite", "1"), ghRun("ci", "failure", "suite", "2")},
			[]map[string]string{lint, workItem}, []string{"gh:lint", "gh:ci"}, false},
		{"cancelled after one of its jobs failed", []map[string]string{ghRun("ci", "cancelled", "suite", "1")},
			[]map[string]string{lint, workItem}, []string{"gh:lint", "gh:ci"}, false},
		{"no check suite to tie them", []map[string]string{ghRun("style", "failure")},
			[]map[string]string{ghRun("lint", "failure"), workItem}, []string{"gh:lint", "gh:style"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, sha, res, err := checksOn(t, tc.runs, tc.checks)
			require.NoError(t, err)
			require.Equal(t, tc.failures, res.Failures)

			f.lookup = func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"nodes": []any{map[string]any{
					"id": "lint", "name": "lint", "status": "COMPLETED", "conclusion": "FAILURE", "isRequired": false,
					"checkSuite": map[string]any{"commit": map[string]string{"oid": sha}},
				}}}})
			}
			update, err := f.ci.ChecksForUpdate(context.Background(), playbook.LandRequest{WorkOrder: wo(), PRNumber: 7}, sha)
			if tc.updates {
				require.NoError(t, err)
				require.True(t, update.Passed)
				return
			}
			require.Equal(t, "RequiredChecksUnknown", nonRetryableType(err), "%v", err)
		})
	}
}
