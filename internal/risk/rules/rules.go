// Package rules is the local-profile risk scorer (ADR-0014 step 10, P07-D01 "start as weighted
// rules"). It reads the diff of the exact head SHA against the Work Order's base branch and applies
// fixed, documented rules: size, sensitive paths, forbidden paths and test deltas. No model, no
// history, no randomness: the same diff and Work Order always give the same level and reasons.
//
// The level is the maximum severity of any finding, so one high finding makes the change high.
// Every finding becomes a human-readable reason; a low result still carries a summary reason so the
// audit event always explains itself.
package rules

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// PathRule raises risk when a changed file matches one of Patterns.
type PathRule struct {
	Name     string
	Patterns []string
	Level    workorder.RiskLevel
	// ExemptClasses are work classes for which touching these paths is the job itself
	// (a dependency upgrade edits lockfiles), so the rule does not fire.
	ExemptClasses []workorder.WorkClass
}

// Config holds every tunable of the scorer. DefaultConfig documents the shipped values.
type Config struct {
	// Size: a change at or above Medium* is medium, at or above High* is high.
	MediumFiles, HighFiles int
	MediumLines, HighLines int // additions + deletions

	Sensitive []PathRule

	// TestPatterns identify test files; SourceExts identify non-test source files.
	TestPatterns []string
	SourceExts   []string
	// RequireTestChange lists work classes where changed source with no test change is medium.
	RequireTestChange []workorder.WorkClass
	// TestDecl matches a line that declares a test; SkipMarker one that disables a test.
	TestDecl, SkipMarker *regexp.Regexp
}

// DefaultConfig returns the shipped defaults (documented in 01-local-profile.md).
func DefaultConfig() Config {
	depClasses := []workorder.WorkClass{workorder.ClassDependencyUpgrade, workorder.ClassCVEPatch}
	return Config{
		MediumFiles: 10, HighFiles: 30,
		MediumLines: 200, HighLines: 800,
		Sensitive: []PathRule{
			{Name: "ci-config", Level: workorder.RiskHigh, Patterns: []string{
				".github/**", ".buildkite/**", ".circleci/**", ".gitlab-ci.yml", "Jenkinsfile", "azure-pipelines.yml"}},
			{Name: "factory-policy", Level: workorder.RiskHigh, Patterns: []string{
				".factory/**", "CODEOWNERS", "**/CODEOWNERS"}},
			{Name: "secrets", Level: workorder.RiskHigh, Patterns: []string{
				".env", ".env.*", "*.pem", "*.key", "id_rsa*", "**/secrets/**"}},
			// What decides which test runner runs and what it collects (spec 266): its configuration,
			// conftest.py, and modules or packages that carry the runner's name.
			{Name: "test-tooling", Level: workorder.RiskHigh, Patterns: []string{
				"conftest.py", "pytest.ini", ".pytest.ini", "pytest.toml", ".pytest.toml", "tox.ini", "setup.cfg",
				"pytest.py", "pytest.pyc", "pytest.so", "pytest.*.so", "pytest.pyd", "pytest.*.pyd",
				"_pytest.py", "_pytest.pyc", "_pytest.so", "_pytest.*.so", "_pytest.pyd", "_pytest.*.pyd",
				"pytest/**", "_pytest/**", "**/pytest/__init__.*", "**/pytest/__main__.*",
				"**/_pytest/__init__.*", "**/_pytest/__main__.*"}},
			{Name: "auth-security", Level: workorder.RiskMedium, Patterns: []string{
				"**/auth/**", "**/authn/**", "**/authz/**", "**/security/**", "**/iam/**"}},
			{Name: "container-build", Level: workorder.RiskMedium, Patterns: []string{
				"Dockerfile", "Dockerfile.*", "*.Dockerfile", "docker-compose*.yml", "docker-compose*.yaml"}},
			{Name: "infrastructure", Level: workorder.RiskMedium, Patterns: []string{
				"**/*.tf", "**/terraform/**", "**/helm/**", "**/k8s/**"}},
			{Name: "migration", Level: workorder.RiskMedium, ExemptClasses: []workorder.WorkClass{workorder.ClassMigration},
				Patterns: []string{"**/migrations/**", "**/migrate/**"}},
			{Name: "dependency-manifest", Level: workorder.RiskMedium, ExemptClasses: depClasses, Patterns: []string{
				"go.mod", "go.sum", "package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml",
				"requirements*.txt", "pyproject.toml", "poetry.lock", "uv.lock", "Pipfile", "Pipfile.lock",
				"Cargo.toml", "Cargo.lock", "pom.xml", "build.gradle", "build.gradle.kts", "Gemfile", "Gemfile.lock"}},
			// The agent puts this file in its system prompt (spec 256), so a person reads every change to it.
			{Name: "agent-instructions", Level: workorder.RiskHigh, Patterns: []string{"AGENTS.md", "**/AGENTS.md"}},
		},
		TestPatterns: []string{
			"**/*_test.go", "**/test_*.py", "**/*_test.py", "**/*.test.*", "**/*.spec.*",
			"**/*Test.java", "**/*Tests.java", "**/*_spec.rb",
			"test/**", "tests/**", "**/test/**", "**/tests/**", "**/__tests__/**",
		},
		SourceExts: []string{".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".java", ".kt", ".rb", ".rs",
			".c", ".cc", ".cpp", ".h", ".cs", ".php", ".swift", ".scala", ".sh"},
		RequireTestChange: []workorder.WorkClass{workorder.ClassFeature, workorder.ClassBugfix},
		TestDecl: regexp.MustCompile(`^\s*(?:func\s+Test\w*\(|func\s+Benchmark\w*\(|(?:async\s+)?def\s+test_\w*\(|` +
			`@Test\b|(?:it|test|describe)\s*\(|(?:it|test|describe)\.each\b|def\s+test\w*\(|it\s+['"])`),
		SkipMarker: regexp.MustCompile(`t\.Skip(?:Now|f)?\(|@pytest\.mark\.(?:skip|xfail)|@unittest\.skip|` +
			`@Disabled\b|@Ignore\b|\b(?:it|test|describe)\.skip\b|\b(?:xit|xtest|xdescribe)\s*\(|\bpytest\.skip\(`),
	}
}

// Scorer implements playbook.RiskScorer.
type Scorer struct {
	Source DiffSource
	Config Config
}

var _ playbook.RiskScorer = (*Scorer)(nil)

// New returns a Scorer with DefaultConfig.
func New(src DiffSource) *Scorer { return &Scorer{Source: src, Config: DefaultConfig()} }

// Score fetches the diff of req.HeadSHA against the Work Order's base branch and scores it.
func (s *Scorer) Score(ctx context.Context, req playbook.RiskRequest) (playbook.RiskResult, error) {
	wo := req.WorkOrder
	d, err := s.Source.Diff(ctx, wo.Target.Repo, wo.Target.BaseBranch, req.HeadSHA)
	// Temporal reads the retry delay and the non-retryable flag only from the outermost error, so a
	// GitHub application error is not wrapped (spec 292).
	var ae *temporal.ApplicationError
	if errors.As(err, &ae) {
		return playbook.RiskResult{}, err
	}
	if err != nil {
		return playbook.RiskResult{}, fmt.Errorf("risk diff %s@%s: %w", wo.Target.Repo, req.HeadSHA, err)
	}
	return s.ScoreDiff(wo, d), nil
}

type finding struct {
	level  workorder.RiskLevel
	reason string
}

// ScoreDiff is the pure part of Score: same inputs, same result.
func (s *Scorer) ScoreDiff(wo workorder.WorkOrder, d Diff) playbook.RiskResult {
	c := s.Config
	var fs []finding
	add := func(l workorder.RiskLevel, format string, args ...any) {
		fs = append(fs, finding{l, fmt.Sprintf(format, args...)})
	}

	if d.Truncated {
		add(workorder.RiskHigh, "diff too large to list completely (%d+ files): cannot be scored, fail closed", len(d.Files))
	}
	if len(d.Files) == 0 && !d.Truncated {
		add(workorder.RiskMedium, "empty diff against %s: nothing to verify", wo.Target.BaseBranch)
	}

	// Size.
	lines := 0
	for _, f := range d.Files {
		lines += f.Additions + f.Deletions
	}
	switch n := len(d.Files); {
	case n >= c.HighFiles:
		add(workorder.RiskHigh, "%d files changed (high at >= %d)", n, c.HighFiles)
	case n >= c.MediumFiles:
		add(workorder.RiskMedium, "%d files changed (medium at >= %d)", n, c.MediumFiles)
	}
	switch {
	case lines >= c.HighLines:
		add(workorder.RiskHigh, "%d lines changed (high at >= %d)", lines, c.HighLines)
	case lines >= c.MediumLines:
		add(workorder.RiskMedium, "%d lines changed (medium at >= %d)", lines, c.MediumLines)
	}

	// Paths and tests, per file.
	var sourceChanged, testChanged bool
	var facts playbook.DiffFacts
	for _, f := range d.Files {
		paths := []string{f.Path}
		if f.PreviousPath != "" {
			paths = append(paths, f.PreviousPath)
		}
		for _, p := range paths {
			if pat, ok := matchAny(wo.Policy.ForbiddenPaths, p, true); ok {
				add(workorder.RiskHigh, "%s touches forbidden path %q", p, pat)
				facts.ForbiddenHits = append(facts.ForbiddenHits, p)
			}
			for _, r := range c.Sensitive {
				if hasClass(r.ExemptClasses, wo.WorkClass) {
					continue
				}
				if _, ok := matchAny(r.Patterns, p, false); ok {
					add(r.Level, "%s matches sensitive path rule %s", p, r.Name)
					if r.Name == "ci-config" {
						facts.VerificationChanged = true // CI definitions are how the change is verified
					}
				}
			}
		}
		if _, isTest := matchAny(c.TestPatterns, f.Path, false); isTest {
			testChanged = true
			for _, r := range s.testWeakening(f) {
				add(workorder.RiskHigh, "%s", r)
				facts.TestsWeakened++
			}
		} else if hasExt(c.SourceExts, f.Path) {
			sourceChanged = true
		}
	}
	if sourceChanged && !testChanged && hasClass(c.RequireTestChange, wo.WorkClass) {
		add(workorder.RiskMedium, "source changed with no test change (required for %s work)", wo.WorkClass)
	}

	res := result(fs, len(d.Files), lines)
	res.Facts = facts
	return res
}

// testWeakening returns reasons why a changed test file looks like the tests got weaker
// (invariant 7: agents never weaken tests).
func (s *Scorer) testWeakening(f File) []string {
	c := s.Config
	if f.Status == "removed" {
		return []string{fmt.Sprintf("test file %s deleted", f.Path)}
	}
	var out []string
	if f.Deletions > f.Additions {
		out = append(out, fmt.Sprintf("test file %s shrank (+%d/-%d lines)", f.Path, f.Additions, f.Deletions))
	}
	var removed, added, skipped int
	for _, line := range strings.Split(f.Patch, "\n") {
		if len(line) < 2 || strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		body := line[1:]
		switch line[0] {
		case '-':
			if c.TestDecl.MatchString(body) {
				removed++
			}
		case '+':
			if c.TestDecl.MatchString(body) {
				added++
			}
			if c.SkipMarker.MatchString(body) {
				skipped++
			}
		}
	}
	if removed > added {
		out = append(out, fmt.Sprintf("%d test(s) removed from %s", removed-added, f.Path))
	}
	if skipped > 0 {
		out = append(out, fmt.Sprintf("%d skip marker(s) added in %s", skipped, f.Path))
	}
	return out
}

// result folds findings into the level, a score in [0,1] and ordered reasons (high first).
func result(fs []finding, files, lines int) playbook.RiskResult {
	level := workorder.RiskLow
	score := 0.1
	for _, f := range fs {
		if f.level.Rank() > level.Rank() {
			level = f.level
		}
		switch f.level {
		case workorder.RiskMedium:
			score += 0.3
		case workorder.RiskHigh:
			score += 0.6
		}
	}
	if score > 1 {
		score = 1
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].level.Rank() > fs[j].level.Rank() })
	reasons := make([]string, 0, len(fs)+1)
	for _, f := range fs {
		reasons = append(reasons, string(f.level)+": "+f.reason)
	}
	if len(fs) == 0 {
		reasons = append(reasons, fmt.Sprintf("low: %d files, %d lines changed; no sensitive, forbidden or test-weakening changes", files, lines))
	}
	return playbook.RiskResult{Level: level, Score: score, Reasons: reasons}
}

func hasClass(list []workorder.WorkClass, c workorder.WorkClass) bool {
	for _, x := range list {
		if x == c {
			return true
		}
	}
	return false
}

func hasExt(exts []string, p string) bool {
	for _, e := range exts {
		if strings.HasSuffix(p, e) {
			return true
		}
	}
	return false
}
