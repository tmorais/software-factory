// Command wocompile compiles an Approved spec plus its issue into a Work Order
// (make wo-from-spec). No model call; the issue comes from `gh` or a JSON file.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "wocompile:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		issueN    = flag.Int("issue", 0, "issue number")
		specPath  = flag.String("spec", "", "spec path, docs/specs/<issue>-<slug>.md")
		id        = flag.String("id", "", "Work Order id, wo-YYYY-NNNNNN")
		issueFile = flag.String("issue-file", "", "issue JSON (gh issue view --json number,title,labels,state); default: run gh")
		cfgFile   = flag.String("config", "", "optional JSON overrides: budget_usd, forbidden_always, forbidden_first_cutover, autonomy, repo, base_branch")
		out       = flag.String("out", "", "write the Work Order here instead of stdout")
		root      = flag.String("root", ".", "repo root (spec and pointer record live under it)")
		created   = flag.String("created-at", "", "optional RFC3339 created_at")
	)
	flag.Parse()
	if *issueN <= 0 || *specPath == "" {
		return fmt.Errorf("usage: wocompile -issue N -spec docs/specs/N-slug.md -id wo-YYYY-NNNNNN [-issue-file f] [-config f] [-out f]")
	}
	text, err := os.ReadFile(filepath.Join(*root, *specPath))
	if err != nil {
		return err
	}
	var raw []byte
	if *issueFile != "" {
		raw, err = os.ReadFile(*issueFile)
	} else {
		raw, err = exec.Command("gh", "issue", "view", fmt.Sprint(*issueN), "--json", "number,title,labels,state").Output()
	}
	if err != nil {
		return fmt.Errorf("read issue: %w", err)
	}
	issue, err := parseIssue(raw, *issueN)
	if err != nil {
		return err
	}
	cfg := wocompile.DefaultConfig()
	if *cfgFile != "" {
		if err := applyConfig(&cfg, *cfgFile); err != nil {
			return err
		}
	}
	res, err := wocompile.Compile(wocompile.Input{
		ID: *id, Issue: issue, SpecPath: *specPath, SpecText: string(text),
		Config: cfg, Env: os.Environ(), CreatedAt: *created,
	})
	if err != nil {
		return err
	}
	if err := preflight(cfg.Repo); err != nil {
		return fmt.Errorf("preflight: %w", err)
	}
	// Pointer record: validate when present, create when missing. Only after a
	// successful compile, so a refusal leaves no file behind.
	ptr := filepath.Join(*root, res.PointerPath)
	if existing, err := os.ReadFile(ptr); err == nil {
		if err := wocompile.ValidatePointer(string(existing), *specPath, issue.Number); err != nil {
			return fmt.Errorf("%s: %w", res.PointerPath, err)
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(ptr), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(ptr, []byte(res.PointerBody), 0o644); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "wocompile: created pointer record", res.PointerPath)
	} else {
		return err
	}
	if *out != "" {
		return os.WriteFile(*out, res.JSON, 0o644)
	}
	_, err = os.Stdout.Write(res.JSON)
	return err
}

type fileConfig struct {
	BudgetUSD       map[string]float64      `json:"budget_usd"`
	ForbiddenAlways *[]string               `json:"forbidden_always"`
	ForbiddenFirst  *[]string               `json:"forbidden_first_cutover"`
	Autonomy        workorder.AutonomyLevel `json:"autonomy"`
	Repo            string                  `json:"repo"`
	BaseBranch      string                  `json:"base_branch"`
}

func applyConfig(cfg *wocompile.Config, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var fc fileConfig
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fc); err != nil {
		return fmt.Errorf("config %s: %w", path, err)
	}
	for k, v := range fc.BudgetUSD {
		cfg.BudgetUSD[workorder.WorkClass(k)] = v
	}
	if fc.ForbiddenAlways != nil {
		cfg.ForbiddenAlways = *fc.ForbiddenAlways
	}
	if fc.ForbiddenFirst != nil {
		cfg.ForbiddenFirst = *fc.ForbiddenFirst
	}
	if fc.Autonomy != "" {
		cfg.Autonomy = fc.Autonomy
	}
	if fc.Repo != "" {
		cfg.Repo = fc.Repo
	}
	if fc.BaseBranch != "" {
		cfg.BaseBranch = fc.BaseBranch
	}
	return nil
}

func parseIssue(raw []byte, requested int) (wocompile.Issue, error) {
	issue, err := wocompile.IssueFromGHJSON(raw)
	if err != nil {
		return wocompile.Issue{}, err
	}
	if issue.Number != requested {
		return wocompile.Issue{}, fmt.Errorf("requested issue #%d but received #%d", requested, issue.Number)
	}
	return issue, nil
}
