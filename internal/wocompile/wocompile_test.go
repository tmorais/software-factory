package wocompile

import (
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
)

const schemaPath = "../../contracts/workorder/v0/workorder.schema.json"
const specPath = "docs/specs/70-wo-compiler.md"

func specText(status, open string) string {
	return `# Spec 70: demo

| Field | Value |
|---|---|
| Issue | #70 |
| Status | ` + status + ` |

## Scenarios

### S70-1: first one
- **Given** a thing.
- **When** it runs
  across two lines.
- **Then** it works.
- **Test level:** unit

### S70-2: second one
- **Given** another thing
- **When** go
- **Then** done
- **Test level:** integration (Postgres)

## Open questions
` + open + "\n"
}

func input(class string) Input {
	return Input{
		ID:       "wo-2026-000070",
		Issue:    Issue{Number: 70, Title: "Compiler", Labels: []string{"p13", class}},
		SpecPath: specPath,
		SpecText: specText("Approved", "None."),
		Config:   DefaultConfig(),
	}
}

func mustCompile(t *testing.T, in Input) Result {
	t.Helper()
	res, err := Compile(in)
	require.NoError(t, err)
	return res
}

// spec: S49-2
// spec: S114-2
func TestCompileValidWorkOrder(t *testing.T) { // spec: S70-1
	res := mustCompile(t, input("feature"))
	require.NoError(t, workorder.Validate(res.WorkOrder))
	require.Equal(t, workorder.A2, res.WorkOrder.AutonomyLevel)
	require.Equal(t, "tmorais/software-factory", res.WorkOrder.Target.Repo)

	sch, err := jsonschema.NewCompiler().Compile(schemaPath)
	require.NoError(t, err)
	inst, err := jsonschema.UnmarshalJSON(strings.NewReader(string(res.JSON)))
	require.NoError(t, err)
	require.NoError(t, sch.Validate(inst))
	require.NotContains(t, string(res.JSON), "created_at")
}

// spec: S49-2
// spec: S114-2
func TestUnitsFromScenarios(t *testing.T) { // spec: S70-2
	res := mustCompile(t, input("feature"))
	require.Equal(t, []string{
		`S70-1: first one. Given a thing. When it runs across two lines. Then it works. Add a test tagged "spec: S70-1" at level unit.`,
		`S70-2: second one. Given another thing. When go. Then done. Add a test tagged "spec: S70-2" at level integration (Postgres).`,
		"Spec: docs/specs/70-wo-compiler.md",
	}, res.WorkOrder.Plan.Units)
	require.Equal(t, []string{"spec:docs/specs/70-wo-compiler.md", "issue:tmorais/software-factory#70"}, res.WorkOrder.Plan.Contracts)
}

// spec: S49-2
// spec: S114-2
func TestVerificationCommand(t *testing.T) { // spec: S70-3
	require.Equal(t, "make verify", mustCompile(t, input("bugfix")).WorkOrder.Plan.VerificationCommand)
}

// spec: S49-2
// spec: S114-2
// spec: S49-11
// spec: S114-11
func TestForbiddenPaths(t *testing.T) { // spec: S70-4
	cfg := DefaultConfig()
	cfg.ForbiddenFirst = append(cfg.ForbiddenFirst, cfg.ForbiddenAlways[0]) // duplicate
	in := input("feature")
	in.Config = cfg
	got := mustCompile(t, in).WorkOrder.Policy.ForbiddenPaths
	for _, p := range append(append([]string{}, cfg.ForbiddenAlways...), DefaultConfig().ForbiddenFirst...) {
		require.Contains(t, got, p)
	}
	require.Contains(t, got, "docs/proofs/**")
	require.Contains(t, got, ".github/**")
	require.Contains(t, cfg.ForbiddenFirst, "Makefile")
	require.Contains(t, got, "Makefile")
	seen := map[string]bool{}
	for _, p := range got {
		require.False(t, seen[p], "duplicate %s", p)
		seen[p] = true
	}
}

// spec: S49-2
// spec: S114-2
func TestBudgetByClass(t *testing.T) { // spec: S70-5
	for class, want := range map[string]float64{
		"feature": 15, "refactor": 15, "bugfix": 8,
		"dependency-upgrade": 5, "cve-patch": 5, "flaky-test": 5,
	} {
		t.Run(class, func(t *testing.T) {
			res := mustCompile(t, input(class))
			require.Equal(t, want, res.WorkOrder.Policy.Budget.MaxUSD)
			require.Equal(t, "self", res.WorkOrder.Policy.Budget.Tier)
		})
	}
	_, err := Compile(input("migration"))
	require.ErrorContains(t, err, "no budget configured for work class migration")

	in := input("feature")
	in.Config.BudgetUSD[workorder.ClassFeature] = 3
	require.Equal(t, 3.0, mustCompile(t, in).WorkOrder.Policy.Budget.MaxUSD)
}

// spec: S114-19
func TestValidatePointer(t *testing.T) { // spec: S70-6
	body := PointerBody(Issue{Number: 70, Title: "Check [compiler](example.md)"}, specPath)
	require.NoError(t, ValidatePointer(body, specPath, 70))

	for name, invalid := range map[string]string{
		"wrong target":    strings.Replace(body, "/"+specPath+")", "/docs/specs/49-self-hosting.md)", 1),
		"substring only":  strings.ReplaceAll(body, specPath, specPath+".bak"),
		"wrong label":     strings.Replace(body, "["+specPath+"]", "[other]", 1),
		"wrong issue":     strings.Replace(body, "- Issue: #70", "- Issue: #700", 1),
		"prose only":      "see #70 " + specPath,
		"duplicate issue": body + "- Issue: #70\n",
		"duplicate spec":  body + "- Spec: [" + specPath + "](../../../../../" + specPath + ")\n",
		"extra link":      body + "[other](other.md)\n",
	} {
		t.Run(name, func(t *testing.T) {
			require.Error(t, ValidatePointer(invalid, specPath, 70))
		})
	}
}

// spec: S114-19
func TestIntentRefAndPointer(t *testing.T) { // spec: S70-6
	res := mustCompile(t, input("feature"))
	require.Equal(t, "aidlc/spaces/factory/intents/70-wo-compiler", res.WorkOrder.IntentRef)
	require.Equal(t, "aidlc/spaces/factory/intents/70-wo-compiler/README.md", res.PointerPath)
	require.Contains(t, res.PointerBody, specPath)
	require.Contains(t, res.PointerBody, "#70")
	require.NoError(t, ValidatePointer(res.PointerBody, specPath, 70))
	require.Error(t, ValidatePointer("see #700 "+specPath, specPath, 70))
	require.Error(t, ValidatePointer("# nothing", specPath, 70))
	require.Error(t, ValidatePointer("see "+specPath, specPath, 70))
}

func TestRefusesUnapprovedOrQuestionedSpec(t *testing.T) { // spec: S70-7
	for name, tc := range map[string]struct{ text, want string }{
		"draft":     {specText("Draft", "None."), `status is "Draft"`},
		"implement": {specText("Implemented", "None."), `status is "Implemented"`},
		"question":  {specText("Approved", "1. Who decides?"), "open questions"},
		"no status": {strings.Replace(specText("Approved", "None."), "| Status | Approved |", "", 1), `status is ""`},
	} {
		t.Run(name, func(t *testing.T) {
			in := input("feature")
			in.SpecText = tc.text
			_, err := Compile(in)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRefusesMissingScenarios(t *testing.T) { // spec: S70-8
	good := specText("Approved", "None.")
	for name, tc := range map[string]struct{ text, want string }{
		"no section":   {strings.Replace(good, "## Scenarios", "## Cases", 1), "no Scenarios section"},
		"no scenarios": {strings.Replace(strings.Replace(good, "### S70-1", "- S70-1", 1), "### S70-2", "- S70-2", 1), "no `### S<issue>-<n>"},
		"no then":      {strings.Replace(good, "- **Then** it works.\n", "", 1), "S70-1 has no Then"},
		"no level":     {strings.Replace(good, "- **Test level:** unit\n", "", 1), "S70-1 has no Test level"},
		"other issue":  {strings.Replace(good, "S70-2", "S71-2", 1), "another issue"},
	} {
		t.Run(name, func(t *testing.T) {
			in := input("feature")
			in.SpecText = tc.text
			_, err := Compile(in)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRefusesAutonomyAboveCeiling(t *testing.T) { // spec: S70-9
	for _, tc := range []struct {
		class string
		level workorder.AutonomyLevel
		ok    bool
	}{
		{"feature", workorder.A3, false},
		{"refactor", workorder.A4, false},
		{"bugfix", workorder.A4, false},
		{"bugfix", workorder.A3, true},
		{"feature", workorder.A2, true},
		{"feature", "A9", false},
	} {
		t.Run(tc.class+string(tc.level), func(t *testing.T) {
			in := input(tc.class)
			in.Config.Autonomy = tc.level
			_, err := Compile(in)
			if tc.ok {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "charter ceiling")
		})
	}
}

func TestDeterministic(t *testing.T) { // spec: S70-10
	a := mustCompile(t, input("feature"))
	b := mustCompile(t, input("feature"))
	require.Equal(t, a.JSON, b.JSON)

	in := input("feature")
	in.CreatedAt = "2026-12-13T10:00:00Z"
	c := mustCompile(t, in)
	require.Contains(t, string(c.JSON), `"created_at": "2026-12-13T10:00:00Z"`)
	in.CreatedAt = "yesterday"
	_, err := Compile(in)
	require.ErrorContains(t, err, "RFC3339")
}

func TestNoSecretsInOutput(t *testing.T) { // spec: S70-11
	env := []string{"ANTHROPIC_API_KEY=supersecretvalue123", "PATH=/usr/bin:/bin:/usr/local/bin", "SHORT_TOKEN=abc"}
	in := input("feature")
	in.Env = env
	res := mustCompile(t, in)
	for _, kv := range env {
		_, v, _ := strings.Cut(kv, "=")
		require.NotContains(t, string(res.JSON)+res.PointerBody, v)
	}

	in.SpecText = strings.Replace(specText("Approved", "None."), "a thing.", "use supersecretvalue123.", 1)
	_, err := Compile(in)
	require.ErrorContains(t, err, "ANTHROPIC_API_KEY")

	in.Env = nil
	in.SpecText = strings.Replace(specText("Approved", "None."), "a thing.", "use ghp_abcdefghijklmnopqrstuvwxyz0123.", 1)
	_, err = Compile(in)
	require.ErrorContains(t, err, "secret-looking")
}

func TestBadIssueInput(t *testing.T) { // spec: S70-12
	in := input("feature")
	in.Issue.Labels = []string{"p13"}
	_, err := Compile(in)
	require.ErrorContains(t, err, "no work class label")

	in.Issue.Labels = []string{"feature", "bugfix"}
	_, err = Compile(in)
	require.ErrorContains(t, err, "several work class labels")

	in = input("feature")
	in.SpecPath = "docs/specs/71-other.md"
	_, err = Compile(in)
	require.ErrorContains(t, err, "belongs to issue #71")

	in.SpecPath = "docs/specs/notaspec.md"
	_, err = Compile(in)
	require.ErrorContains(t, err, "spec path must look like")
}

func TestIssueFromGHJSON(t *testing.T) { // spec: S70-12
	is, err := IssueFromGHJSON([]byte(`{"number":70,"title":"T","state":"OPEN","labels":[{"name":"feature"}]}`))
	require.NoError(t, err)
	require.Equal(t, Issue{Number: 70, Title: "T", State: "OPEN", Labels: []string{"feature"}}, is)
	_, err = IssueFromGHJSON([]byte(`{}`))
	require.Error(t, err)
	_, err = IssueFromGHJSON([]byte(`nope`))
	require.Error(t, err)
}

// spec: S49-2
// spec: S114-2
// spec: S49-11
// spec: S114-11
func TestForbiddenPathsAreAdditive(t *testing.T) { // spec: S70-4
	in := input("feature")
	in.Config.ForbiddenAlways = []string{"docs/x"}
	in.Config.ForbiddenFirst = nil
	got := mustCompile(t, in).WorkOrder.Policy.ForbiddenPaths
	require.Subset(t, got, DefaultConfig().ForbiddenAlways)
	require.Subset(t, got, DefaultConfig().ForbiddenFirst)
	require.Contains(t, got, "docs/x")
}

func TestConfiguredBudgetCannotRaiseCap(t *testing.T) { // spec: S70-5
	for _, class := range []workorder.WorkClass{workorder.ClassFeature, workorder.ClassMigration} {
		in := input(string(class))
		in.Config.BudgetUSD[class] = 16
		_, err := Compile(in)
		require.ErrorContains(t, err, string(class))
	}
}

func TestSecretsBeforeEscaping(t *testing.T) { // spec: S70-11
	in := input("feature")
	in.Env = []string{`EXAMPLE_TOKEN=quoted"value`}
	in.SpecText += `quoted"value`
	_, err := Compile(in)
	require.ErrorContains(t, err, "EXAMPLE_TOKEN")
	in = input("feature")
	in.Issue.Title = "github_pat_" + strings.Repeat("x", 30)
	_, err = Compile(in)
	require.ErrorContains(t, err, "secret-looking")
}
