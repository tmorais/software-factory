// Package wocompile turns an Approved spec plus its GitHub issue into a v0 Work
// Order for this repo (self-hosting, docs/specs/70-wo-compiler.md). It is
// deterministic, makes no model call and no network call.
package wocompile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tmorais/software-factory/internal/workorder"
)

// Issue is the part of a GitHub issue the compiler reads. IssueFromGHJSON parses
// the output of `gh issue view --json number,title,labels,state`.
type Issue struct {
	Number int
	Title  string
	Labels []string
	State  string
}

// Config holds everything an operator may tune. DefaultConfig follows the
// spec-49 defaults (ADR-0025, #61).
type Config struct {
	Tenant          workorder.Tenant
	Repo            string
	BaseBranch      string
	Principal       string
	BudgetTier      string
	BudgetUSD       map[workorder.WorkClass]float64
	ForbiddenAlways []string
	ForbiddenFirst  []string
	// Autonomy overrides the start level; empty means A2. It is never allowed
	// above workorder.MaxAutonomy for the class.
	Autonomy workorder.AutonomyLevel
}

// DefaultConfig returns the spec-49 recommended values.
func DefaultConfig() Config {
	return Config{
		Tenant:     workorder.Tenant{Org: "tmorais", Team: "factory", Project: "software-factory"},
		Repo:       "tmorais/software-factory",
		BaseBranch: "main",
		Principal:  "agent://factory/self-hosting@software-factory",
		BudgetTier: "self",
		BudgetUSD: map[workorder.WorkClass]float64{
			workorder.ClassFeature:           15,
			workorder.ClassRefactor:          15,
			workorder.ClassBugfix:            8,
			workorder.ClassDependencyUpgrade: 5,
			workorder.ClassCVEPatch:          5,
			workorder.ClassFlakyTest:         5,
		},
		ForbiddenAlways: []string{
			".claude/**", ".github/**", "docs/proofs/**", "internal/workorder/charter.go",
			"policies/**", "docs/blueprint/decisions/**", "AGENTS.md", "CLAUDE.md", "deploy/flags/**",
		},
		ForbiddenFirst: []string{
			"internal/playbook/workflow.go", "internal/killswitch/**", "internal/lander/**",
			"internal/policy/**", "internal/risk/**", "internal/audit/**", "internal/forge/**",
			"contracts/workorder/**", "Makefile", "deploy/**", "scripts/**", ".gitignore",
		},
	}
}

// Input is one compilation request. Env is only used to refuse output that would
// leak a secret-looking environment value; pass os.Environ() from the CLI.
type Input struct {
	ID        string
	Issue     Issue
	SpecPath  string // repo-relative, docs/specs/<n>-<slug>.md
	SpecText  string
	Config    Config
	Env       []string
	CreatedAt string // optional RFC3339; empty leaves created_at out
}

// Result is the compiled Work Order and the pointer record it refers to.
type Result struct {
	WorkOrder   workorder.WorkOrder
	JSON        []byte
	PointerPath string // aidlc/spaces/factory/intents/<issue>-<slug>/README.md
	PointerBody string
}

var (
	specPathRe = regexp.MustCompile(`^docs/specs/(\d+)-([a-z0-9][a-z0-9-]*)\.md$`)
	classes    = []workorder.WorkClass{
		workorder.ClassFeature, workorder.ClassBugfix, workorder.ClassDependencyUpgrade,
		workorder.ClassCVEPatch, workorder.ClassMigration, workorder.ClassFlakyTest, workorder.ClassRefactor,
	}
	secretKeyRe  = regexp.MustCompile(`(?i)(KEY|TOKEN|SECRET|PASSWORD|CREDENTIAL)`)
	secretTextRe = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----|\bgithub_pat_[A-Za-z0-9_]{20,}|\bgh[pousr]_[A-Za-z0-9]{20,}|\bsk-[A-Za-z0-9_-]{20,}|\bAKIA[0-9A-Z]{16}\b`)
)

// Compile validates the inputs and builds the Work Order. Every refusal is an
// error; nothing is partially emitted.
func Compile(in Input) (Result, error) {
	if err := checkSecrets(in.Env, in.SpecText+"\n"+in.Issue.Title); err != nil {
		return Result{}, err
	}
	cfg := in.Config
	defaults := DefaultConfig()
	m := specPathRe.FindStringSubmatch(in.SpecPath)
	if m == nil {
		return Result{}, fmt.Errorf("spec path must look like docs/specs/<issue>-<slug>.md, got %q", in.SpecPath)
	}
	if n, _ := strconv.Atoi(m[1]); n != in.Issue.Number {
		return Result{}, fmt.Errorf("spec %s belongs to issue #%s, not #%d", in.SpecPath, m[1], in.Issue.Number)
	}
	slug := m[2]

	class, err := classOf(in.Issue.Labels)
	if err != nil {
		return Result{}, err
	}
	spec, err := ParseSpec(in.SpecText, in.Issue.Number)
	if err != nil {
		return Result{}, err
	}
	if spec.Status != "Approved" {
		return Result{}, fmt.Errorf("spec status is %q, only Approved specs compile", spec.Status)
	}
	if spec.OpenQuestions {
		return Result{}, errors.New("spec still lists open questions; the owner must answer them first")
	}

	level := cfg.Autonomy
	if level == "" {
		level = workorder.A2
	}
	if ceiling := workorder.MaxAutonomy[class]; level.Rank() < 0 || level.Rank() > ceiling.Rank() {
		return Result{}, fmt.Errorf("autonomy %s is above the charter ceiling %s for %s (workorder.MaxAutonomy)", level, ceiling, class)
	}
	usd, ok := cfg.BudgetUSD[class]
	if !ok || usd <= 0 || defaults.BudgetUSD[class] == 0 {
		return Result{}, fmt.Errorf("no budget configured for work class %s", class)
	}
	if usd > defaults.BudgetUSD[class] {
		return Result{}, fmt.Errorf("budget exceeds ADR-0025 limit for %s", class)
	}
	risk := workorder.RiskMedium
	switch class {
	case workorder.ClassDependencyUpgrade, workorder.ClassCVEPatch, workorder.ClassFlakyTest:
		risk = workorder.RiskLow
	}

	units := make([]string, 0, len(spec.Scenarios)+1)
	for _, s := range spec.Scenarios {
		units = append(units, fmt.Sprintf(`%s: %s. Given %s. When %s. Then %s. Add a test tagged "spec: %s" at level %s.`,
			s.ID, trimDot(s.Title), trimDot(s.Given), trimDot(s.When), trimDot(s.Then), s.ID, trimDot(s.Level)))
	}
	units = append(units, "Spec: "+in.SpecPath)

	dir := fmt.Sprintf("aidlc/spaces/factory/intents/%d-%s", in.Issue.Number, slug)
	forbidden := dedupe(slices.Concat(defaults.ForbiddenAlways, defaults.ForbiddenFirst, cfg.ForbiddenAlways, cfg.ForbiddenFirst))

	wo := workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            in.ID,
		Tenant:        cfg.Tenant,
		Target:        workorder.Target{Repo: cfg.Repo, BaseBranch: cfg.BaseBranch},
		WorkClass:     class,
		AutonomyLevel: level,
		IntentRef:     dir,
		Plan: workorder.Plan{
			Units:               units,
			Contracts:           []string{"spec:" + in.SpecPath, fmt.Sprintf("issue:%s#%d", cfg.Repo, in.Issue.Number)},
			VerificationCommand: "make verify",
		},
		Policy: workorder.Policy{
			RiskCeiling:    risk,
			ForbiddenPaths: forbidden,
			Budget:         workorder.Budget{Tier: cfg.BudgetTier, MaxUSD: usd},
		},
		Provenance: workorder.Provenance{RequestedBy: workorder.SourceHuman, Principal: cfg.Principal},
	}
	if in.CreatedAt != "" {
		if err := wo.CreatedAt.UnmarshalText([]byte(in.CreatedAt)); err != nil {
			return Result{}, fmt.Errorf("created-at must be RFC3339: %w", err)
		}
	}
	if err := workorder.Validate(wo); err != nil {
		return Result{}, err
	}

	body, err := marshal(wo)
	if err != nil {
		return Result{}, err
	}
	pointer := PointerBody(in.Issue, in.SpecPath)
	if err := checkSecrets(in.Env, string(body)+pointer); err != nil {
		return Result{}, err
	}
	return Result{WorkOrder: wo, JSON: body, PointerPath: dir + "/README.md", PointerBody: pointer}, nil
}

func pointerFields(issue int, specPath string) (string, string) {
	return fmt.Sprintf("- Issue: #%d", issue), fmt.Sprintf("- Spec: [%s](../../../../../%s)", specPath, specPath)
}

// PointerBody is the aidlc pointer record: it only links the spec and the issue.
func PointerBody(is Issue, specPath string) string {
	issue, spec := pointerFields(is.Number, specPath)
	return fmt.Sprintf("# Intent: %s\n\nPointer record for the AI-DLC intent behind issue #%d (docs/specs/49-self-hosting.md, open question 6).\n\n%s\n%s\n",
		oneLine(is.Title), is.Number, issue, spec)
}

// ValidatePointer checks the two canonical fields independently of the surrounding prose.
func ValidatePointer(body, specPath string, issue int) error {
	wantIssue, wantSpec := pointerFields(issue, specPath)
	var foundIssue, foundSpec bool
	// The generated heading contains the free-form issue title.
	if strings.HasPrefix(body, "# Intent: ") {
		_, body, _ = strings.Cut(body, "\n")
	}
	for raw := range strings.Lines(body) {
		line := strings.TrimSpace(raw)
		switch {
		case line == wantIssue && !foundIssue:
			foundIssue = true
		case line == wantSpec && !foundSpec:
			foundSpec = true
		case strings.HasPrefix(line, "- Issue:"), strings.HasPrefix(line, "- Spec:"), strings.Contains(line, "]("):
			return fmt.Errorf("pointer record contains an unexpected field or link")
		}
	}
	if !foundSpec {
		return fmt.Errorf("pointer record does not link the spec %s", specPath)
	}
	if !foundIssue {
		return fmt.Errorf("pointer record does not mention issue #%d", issue)
	}
	return nil
}

func classOf(labels []string) (workorder.WorkClass, error) {
	var found []workorder.WorkClass
	for _, c := range classes {
		for _, l := range labels {
			if l == string(c) {
				found = append(found, c)
				break
			}
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New("issue has no work class label (feature, bugfix, refactor, dependency-upgrade, cve-patch, flaky-test, migration)")
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("issue has several work class labels: %v", found)
}

// marshal emits indented JSON with sorted keys and without an unset created_at.
func marshal(wo workorder.WorkOrder) ([]byte, error) {
	raw, err := json.Marshal(wo)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if wo.CreatedAt.IsZero() {
		delete(m, "created_at")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func checkSecrets(env []string, out string) error {
	if secretTextRe.MatchString(out) {
		return errors.New("refusing to emit: the output contains a secret-looking token")
	}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && len(v) >= 8 && secretKeyRe.MatchString(k) && strings.Contains(out, v) {
			return fmt.Errorf("refusing to emit: the output contains the value of environment variable %s", k)
		}
	}
	return nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = path.Clean(strings.TrimSpace(s))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func trimDot(s string) string { return strings.TrimRight(strings.TrimSpace(s), ".") }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
