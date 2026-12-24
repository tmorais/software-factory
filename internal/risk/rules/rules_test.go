package rules

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

func wo(class workorder.WorkClass, forbidden ...string) workorder.WorkOrder {
	return workorder.WorkOrder{
		ID: "wo-1", WorkClass: class,
		Target: workorder.Target{Repo: "o/r", BaseBranch: "main"},
		Policy: workorder.Policy{ForbiddenPaths: forbidden},
	}
}

func mod(path string, add, del int) File {
	return File{Path: path, Status: "modified", Additions: add, Deletions: del}
}

func manyFiles(n int) []File {
	var fs []File
	for i := 0; i < n; i++ {
		fs = append(fs, mod(fmt.Sprintf("docs/f%d.md", i), 1, 0))
	}
	return fs
}

func goTestPatch(removed, added string) string {
	return "@@ -1,3 +1,3 @@\n-" + removed + "\n+" + added + "\n"
}

// spec: S49-11
// spec: S114-11
func TestScoreDiff(t *testing.T) {
	tests := []struct {
		name   string
		wo     workorder.WorkOrder
		diff   Diff
		level  workorder.RiskLevel
		reason string // substring expected in some reason; "" for none
	}{
		{"small docs change is low", wo(workorder.ClassFeature), Diff{Files: []File{mod("README.md", 3, 1)}},
			workorder.RiskLow, "1 files, 4 lines changed"},
		{"feature with source and test is low", wo(workorder.ClassFeature),
			Diff{Files: []File{mod("a.go", 10, 2), mod("a_test.go", 20, 0)}}, workorder.RiskLow, ""},

		// size
		{"files at medium threshold", wo(workorder.ClassRefactor), Diff{Files: manyFiles(10)}, workorder.RiskMedium, "10 files changed"},
		{"files below medium threshold", wo(workorder.ClassRefactor), Diff{Files: manyFiles(9)}, workorder.RiskLow, ""},
		{"files at high threshold", wo(workorder.ClassRefactor), Diff{Files: manyFiles(30)}, workorder.RiskHigh, "30 files changed"},
		{"lines at medium threshold", wo(workorder.ClassRefactor), Diff{Files: []File{mod("docs/a.md", 150, 50)}}, workorder.RiskMedium, "200 lines changed"},
		{"lines below medium threshold", wo(workorder.ClassRefactor), Diff{Files: []File{mod("docs/a.md", 150, 49)}}, workorder.RiskLow, ""},
		{"lines at high threshold", wo(workorder.ClassRefactor), Diff{Files: []File{mod("docs/a.md", 800, 0)}}, workorder.RiskHigh, "800 lines changed"},

		// truncation and empty
		{"truncated diff fails closed", wo(workorder.ClassRefactor), Diff{Files: manyFiles(3), Truncated: true}, workorder.RiskHigh, "cannot be scored"},
		{"empty diff is medium", wo(workorder.ClassRefactor), Diff{}, workorder.RiskMedium, "empty diff"},

		// forbidden paths
		{"forbidden path glob", wo(workorder.ClassDependencyUpgrade, "infra/prod/**"), Diff{Files: []File{mod("infra/prod/main.tf", 1, 1)}},
			workorder.RiskHigh, `forbidden path "infra/prod/**"`},
		{"forbidden path by file name anywhere", wo(workorder.ClassDependencyUpgrade, "Makefile"), Diff{Files: []File{mod("sub/Makefile", 1, 1)}},
			workorder.RiskHigh, "forbidden path"},
		{"forbidden path star crosses slash like fnmatch", wo(workorder.ClassBugfix, "src/*.py"), Diff{Files: []File{mod("src/a/b.py", 1, 1), mod("src/a/b_test.py", 1, 0)}},
			workorder.RiskHigh, "forbidden path"},
		{"forbidden path via rename source", wo(workorder.ClassBugfix, "secret/**"),
			Diff{Files: []File{{Path: "open/x.md", PreviousPath: "secret/x.md", Status: "renamed"}}}, workorder.RiskHigh, "secret/x.md"},
		{"forbidden path not touched", wo(workorder.ClassBugfix, ".github/**"), Diff{Files: []File{mod("README.md", 1, 1)}}, workorder.RiskLow, ""},

		// sensitive paths
		{"workflow file is high", wo(workorder.ClassBugfix), Diff{Files: []File{mod(".github/workflows/ci.yml", 1, 1)}}, workorder.RiskHigh, "ci-config"},
		{"env file is high", wo(workorder.ClassBugfix), Diff{Files: []File{mod("deploy/.env", 1, 1)}}, workorder.RiskHigh, "secrets"},
		{"auth dir is medium", wo(workorder.ClassRefactor), Diff{Files: []File{mod("svc/auth/login.md", 1, 1)}}, workorder.RiskMedium, "auth-security"},
		{"dockerfile is medium", wo(workorder.ClassRefactor), Diff{Files: []File{mod("deploy/Dockerfile", 1, 1)}}, workorder.RiskMedium, "container-build"},
		{"terraform is medium", wo(workorder.ClassRefactor), Diff{Files: []File{mod("infra/main.tf", 1, 1)}}, workorder.RiskMedium, "infrastructure"},
		{"migration dir is medium", wo(workorder.ClassBugfix), Diff{Files: []File{mod("db/migrations/001.sql", 1, 1), mod("a_test.go", 1, 1)}}, workorder.RiskMedium, "migration"},
		{"migration class exempt from migration rule", wo(workorder.ClassMigration), Diff{Files: []File{mod("db/migrations/001.sql", 1, 1)}}, workorder.RiskLow, ""},
		{"lockfile on bugfix is medium", wo(workorder.ClassBugfix), Diff{Files: []File{mod("go.sum", 1, 1)}}, workorder.RiskMedium, "dependency-manifest"},
		{"lockfile on dependency-upgrade is exempt", wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{mod("requirements.txt", 1, 1)}}, workorder.RiskLow, ""},
		{"lockfile on cve-patch is exempt", wo(workorder.ClassCVEPatch), Diff{Files: []File{mod("package-lock.json", 1, 1)}}, workorder.RiskLow, ""},
		{"workflow stays high on dependency-upgrade", wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{mod(".github/workflows/ci.yml", 1, 1)}}, workorder.RiskHigh, "ci-config"},

		// tests
		{"deleted test file is high", wo(workorder.ClassBugfix),
			Diff{Files: []File{mod("a.go", 1, 1), {Path: "a_test.go", Status: "removed", Deletions: 40}}}, workorder.RiskHigh, "a_test.go deleted"},
		{"shrunk test file is high", wo(workorder.ClassBugfix), Diff{Files: []File{mod("a.go", 1, 1), mod("a_test.go", 2, 10)}}, workorder.RiskHigh, "shrank"},
		{"test declaration removed is high", wo(workorder.ClassBugfix),
			Diff{Files: []File{{Path: "a_test.go", Status: "modified", Additions: 1, Deletions: 1, Patch: goTestPatch("func TestOld(t *testing.T) {", "// gone")}}},
			workorder.RiskHigh, "1 test(s) removed"},
		{"test declaration replaced is not weakening", wo(workorder.ClassBugfix),
			Diff{Files: []File{{Path: "a_test.go", Status: "modified", Additions: 1, Deletions: 1, Patch: goTestPatch("func TestOld(t *testing.T) {", "func TestNew(t *testing.T) {")}}},
			workorder.RiskLow, ""},
		{"python test removed is high", wo(workorder.ClassFlakyTest),
			Diff{Files: []File{{Path: "tests/test_a.py", Status: "modified", Additions: 1, Deletions: 1, Patch: goTestPatch("def test_a():", "pass")}}},
			workorder.RiskHigh, "test(s) removed"},
		{"skip marker added is high", wo(workorder.ClassFlakyTest),
			Diff{Files: []File{{Path: "a_test.go", Status: "modified", Additions: 2, Deletions: 0, Patch: "@@ -1,1 +1,3 @@\n+\tt.Skip(\"flaky\")\n+\n"}}},
			workorder.RiskHigh, "skip marker"},
		{"pytest skip added is high", wo(workorder.ClassFlakyTest),
			Diff{Files: []File{{Path: "tests/test_a.py", Status: "modified", Additions: 1, Deletions: 0, Patch: "@@ -1 +1,2 @@\n+@pytest.mark.skip\n"}}},
			workorder.RiskHigh, "skip marker"},
		{"test file grows is low", wo(workorder.ClassFlakyTest), Diff{Files: []File{mod("a_test.go", 20, 3)}}, workorder.RiskLow, ""},
		{"source without test change on feature is medium", wo(workorder.ClassFeature), Diff{Files: []File{mod("a.go", 5, 1)}}, workorder.RiskMedium, "no test change"},
		{"source without test change on bugfix is medium", wo(workorder.ClassBugfix), Diff{Files: []File{mod("a.py", 5, 1)}}, workorder.RiskMedium, "no test change"},
		{"source without test change on refactor is low", wo(workorder.ClassRefactor), Diff{Files: []File{mod("a.go", 5, 1)}}, workorder.RiskLow, ""},
		{"source without test change on dependency-upgrade is low", wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{mod("a.go", 5, 1)}}, workorder.RiskLow, ""},
		{"docs only on feature is low", wo(workorder.ClassFeature), Diff{Files: []File{mod("docs/a.md", 5, 1)}}, workorder.RiskLow, ""},
		{"test dir file counts as test", wo(workorder.ClassBugfix), Diff{Files: []File{mod("a.js", 5, 1), mod("tests/helper.js", 5, 1)}}, workorder.RiskLow, ""},
	}
	s := New(nil)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := s.ScoreDiff(tt.wo, tt.diff)
			require.Equal(t, tt.level, res.Level, "reasons: %v", res.Reasons)
			require.NotEmpty(t, res.Reasons)
			require.GreaterOrEqual(t, res.Score, 0.0)
			require.LessOrEqual(t, res.Score, 1.0)
			if tt.reason != "" {
				require.Contains(t, strings.Join(res.Reasons, "\n"), tt.reason)
			}
			if tt.level == workorder.RiskLow {
				require.True(t, strings.HasPrefix(res.Reasons[0], "low: "), res.Reasons)
			}
		})
	}
}

func TestReasonsOrderedHighFirstAndDeterministic(t *testing.T) {
	s := New(nil)
	d := Diff{Files: []File{mod("a.go", 5, 1), mod(".github/workflows/ci.yml", 1, 1)}}
	w := wo(workorder.ClassFeature)
	first := s.ScoreDiff(w, d)
	require.Equal(t, workorder.RiskHigh, first.Level)
	require.True(t, strings.HasPrefix(first.Reasons[0], "high: "), first.Reasons)
	require.True(t, strings.HasPrefix(first.Reasons[len(first.Reasons)-1], "medium: "), first.Reasons)
	for i := 0; i < 5; i++ {
		require.Equal(t, first, s.ScoreDiff(w, d))
	}
}

func TestGreenLaneInteraction(t *testing.T) {
	s := New(nil)
	low := s.ScoreDiff(wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{mod("requirements.txt", 1, 1)}})
	require.True(t, workorder.GreenLaneEligible(workorder.A3, low.Level, workorder.RiskLow))
	high := s.ScoreDiff(wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{mod(".github/workflows/ci.yml", 1, 1)}})
	require.False(t, workorder.GreenLaneEligible(workorder.A3, high.Level, workorder.RiskHigh))
}

type fakeSource struct {
	d                Diff
	err              error
	repo, base, head string
}

func (f *fakeSource) Diff(_ context.Context, repo, base, head string) (Diff, error) {
	f.repo, f.base, f.head = repo, base, head
	return f.d, f.err
}

func TestScoreUsesRepoBaseAndHead(t *testing.T) {
	src := &fakeSource{d: Diff{Files: []File{mod("README.md", 1, 1)}}}
	res, err := New(src).Score(context.Background(), playbook.RiskRequest{WorkOrder: wo(workorder.ClassBugfix), HeadSHA: "abc"})
	require.NoError(t, err)
	require.Equal(t, workorder.RiskLow, res.Level)
	require.Equal(t, []string{"o/r", "main", "abc"}, []string{src.repo, src.base, src.head})
}

func TestScoreWrapsSourceError(t *testing.T) {
	src := &fakeSource{err: fmt.Errorf("boom")}
	_, err := New(src).Score(context.Background(), playbook.RiskRequest{WorkOrder: wo(workorder.ClassBugfix), HeadSHA: "abc"})
	require.ErrorContains(t, err, "o/r@abc")
	require.ErrorContains(t, err, "boom")
}

func TestMatchPath(t *testing.T) {
	tests := []struct {
		pattern, path string
		lax, want     bool
	}{
		{".github/**", ".github/workflows/ci.yml", false, true},
		{".github/**", "x/.github/a", false, false},
		{"**/migrations/**", "migrations/1.sql", false, true},
		{"**/migrations/**", "a/b/migrations/1.sql", false, true},
		{"*.pem", "certs/a.pem", false, true}, // no slash: matches the file name anywhere
		{"src/*.py", "src/a.py", false, true},
		{"src/*.py", "src/a/b.py", false, false},
		{"src/*.py", "src/a/b.py", true, true},
		{"Dockerfile.*", "svc/Dockerfile.prod", false, true},
		{"a?c", "abc", false, true},
		{"a?c", "a/c", false, false},
		{"a.b", "axb", false, false}, // dot is literal
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, matchPath(tt.pattern, tt.path, tt.lax), "%s vs %s lax=%v", tt.pattern, tt.path, tt.lax)
	}
}

func TestFactsForPolicyGate(t *testing.T) {
	s := New(nil)
	d := Diff{Files: []File{
		mod("infra/prod/main.tf", 1, 1),
		{Path: "a_test.go", Status: "removed", Deletions: 5},
		mod(".github/workflows/ci.yml", 1, 0),
	}}
	res := s.ScoreDiff(wo(workorder.ClassBugfix, "infra/prod/**"), d)
	require.Equal(t, []string{"infra/prod/main.tf"}, res.Facts.ForbiddenHits)
	require.Equal(t, 1, res.Facts.TestsWeakened)
	require.True(t, res.Facts.VerificationChanged)

	clean := s.ScoreDiff(wo(workorder.ClassBugfix, "infra/prod/**"), Diff{Files: []File{mod("a.go", 1, 1), mod("a_test.go", 2, 0)}})
	require.Equal(t, playbook.DiffFacts{}, clean.Facts)
}

// spec: S292-9
func TestScoreKeepsGitHubErrorsOutermost(t *testing.T) {
	for _, tc := range []struct {
		name, header, value, typ string
		nonRetryable             bool
		delay                    time.Duration
	}{
		{"rate limit", "Retry-After", "90", forge.RateLimitedType, false, 90 * time.Second},
		{"permission", "X-Accepted-GitHub-Permissions", "contents=read", "GitHubClientError", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(tc.header, tc.value)
				w.WriteHeader(http.StatusForbidden)
			}))
			defer srv.Close()
			s := New(GitHubDiff{GH: forge.GitHub{Base: srv.URL, Tokens: forge.StaticToken("t")}})
			_, err := s.Score(context.Background(), playbook.RiskRequest{HeadSHA: "abc"})
			info := temporal.GetDefaultFailureConverter().ErrorToFailure(err).GetApplicationFailureInfo()
			require.Equal(t, tc.typ, info.GetType())
			require.Equal(t, tc.nonRetryable, info.GetNonRetryable())
			require.Equal(t, tc.delay, info.GetNextRetryDelay().AsDuration())
		})
	}
}

// spec: S256-10
func TestAgentInstructionsAreHighRisk(t *testing.T) {
	tests := []struct {
		name  string
		file  File
		level workorder.RiskLevel
	}{
		{"root", mod("AGENTS.md", 2, 0), workorder.RiskHigh},
		{"nested", mod("svc/api/AGENTS.md", 2, 0), workorder.RiskHigh},
		{"added", File{Path: "AGENTS.md", Status: "added", Additions: 2}, workorder.RiskHigh},
		{"removed", File{Path: "AGENTS.md", Status: "removed", Deletions: 2}, workorder.RiskHigh},
		{"renamed away", File{Path: "docs/old.md", PreviousPath: "AGENTS.md", Status: "renamed"}, workorder.RiskHigh},
		{"other suffix", mod("AGENTS.md.bak", 2, 0), workorder.RiskLow},
		{"other prefix", mod("docs/MY-AGENTS.md", 2, 0), workorder.RiskLow},
	}
	classes := []workorder.WorkClass{workorder.ClassDependencyUpgrade, workorder.ClassCVEPatch,
		workorder.ClassMigration, workorder.ClassBugfix, workorder.ClassRefactor}
	for _, tt := range tests {
		for _, class := range classes { // no work class is exempt
			res := New(nil).ScoreDiff(wo(class), Diff{Files: []File{tt.file}})
			require.Equal(t, tt.level, res.Level, "%s %s: %v", tt.name, class, res.Reasons)
		}
	}
}
