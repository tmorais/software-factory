package rules

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
)

// spec: S266-3
func TestTestToolingChangesAreHigh(t *testing.T) {
	paths := []string{
		"conftest.py", "agents/tests/conftest.py",
		"pytest.ini", "agents/.pytest.ini", "pytest.toml", ".pytest.toml", "tox.ini", "py/setup.cfg",
		"pytest.py", "agents/pytest.py", "agents/src/_pytest.py", "pytest.pyc", "agents/pytest.so",
		"pytest.cpython-312-x86_64-linux-gnu.so", "_pytest.pyd",
		"pytest/__init__.py", "agents/pytest/__main__.py", "agents/src/_pytest/__init__.py", "pytest/runner.py",
	}
	for _, p := range paths {
		for _, status := range []string{"added", "modified", "removed"} {
			t.Run(status+" "+p, func(t *testing.T) {
				got := New(nil).ScoreDiff(wo(workorder.ClassDependencyUpgrade),
					Diff{Files: []File{{Path: p, Status: status, Additions: 1}}})
				require.Equal(t, workorder.RiskHigh, got.Level, got.Reasons)
				require.Contains(t, got.Reasons, "high: "+p+" matches sensitive path rule test-tooling")
			})
		}
	}
	t.Run("renamed away", func(t *testing.T) {
		got := New(nil).ScoreDiff(wo(workorder.ClassDependencyUpgrade), Diff{Files: []File{
			{Path: "tests/helpers.py", PreviousPath: "tests/conftest.py", Status: "renamed"}}})
		require.Equal(t, workorder.RiskHigh, got.Level, got.Reasons)
	})
}

// spec: S266-4
func TestOrdinaryFilesDoNotMatchTestTooling(t *testing.T) {
	tests := []struct {
		name  string
		class workorder.WorkClass
		files []File
		want  workorder.RiskLevel
	}{
		{"bugfix with source and test", workorder.ClassBugfix,
			[]File{mod("agents/src/a.py", 3, 1), mod("agents/tests/test_a.py", 5, 0)}, workorder.RiskLow},
		{"tests in a directory named after the runner", workorder.ClassBugfix,
			[]File{mod("tests/pytest/test_a.py", 5, 0)}, workorder.RiskLow},
		{"similar names", workorder.ClassBugfix,
			[]File{mod("tests/test_conftest.py", 1, 0), mod("tests/test_pytest.py", 1, 0),
				mod("docs/pytest.md", 1, 0), mod("src/pytest_helpers.py", 1, 0)}, workorder.RiskLow},
		{"pyproject keeps its own rule", workorder.ClassBugfix,
			[]File{mod("agents/pyproject.toml", 1, 0), mod("agents/tests/test_a.py", 1, 0)}, workorder.RiskMedium},
		{"pyproject stays exempt for dependency work", workorder.ClassDependencyUpgrade,
			[]File{mod("agents/pyproject.toml", 1, 1)}, workorder.RiskLow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(nil).ScoreDiff(wo(tt.class), Diff{Files: tt.files})
			require.Equal(t, tt.want, got.Level, got.Reasons)
		})
	}
}
