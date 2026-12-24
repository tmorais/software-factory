package rules_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	policycedar "github.com/tmorais/software-factory/internal/policy/cedar"
	"github.com/tmorais/software-factory/internal/risk/rules"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/policies"
)

type source struct{ files []rules.File }

func (s source) Diff(context.Context, string, string, string) (rules.Diff, error) {
	return rules.Diff{Files: s.files}, nil
}

// spec: S256-11
func TestAgentInstructionEditIsNotAutoLanded(t *testing.T) {
	gate, err := policycedar.New(policies.FS)
	require.NoError(t, err)
	order := workorder.WorkOrder{
		ID: "wo-1", WorkClass: workorder.ClassDependencyUpgrade, AutonomyLevel: workorder.A3,
		Target: workorder.Target{Repo: "o/r", BaseBranch: "main"},
		Policy: workorder.Policy{RiskCeiling: workorder.RiskLow, ForbiddenPaths: []string{".github/**", "Makefile"}},
	}
	bump := rules.File{Path: "requirements.txt", Status: "modified", Additions: 1, Deletions: 1}
	edit := rules.File{Path: "AGENTS.md", Status: "modified", Additions: 3}

	decide := func(files ...rules.File) playbook.GateDecision {
		risk, err := rules.New(source{files}).Score(context.Background(), playbook.RiskRequest{WorkOrder: order, HeadSHA: "abc"})
		require.NoError(t, err)
		d, err := gate.Evaluate(context.Background(), playbook.GateRequest{WorkOrder: order, Risk: risk, HeadSHA: "abc"})
		require.NoError(t, err)
		return d
	}
	require.Equal(t, playbook.GateAllowLand, decide(bump).Outcome)
	require.Equal(t, playbook.GateRequireHuman, decide(bump, edit).Outcome)
}
