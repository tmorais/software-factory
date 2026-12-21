package cedar_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	policycedar "github.com/tmorais/software-factory/internal/policy/cedar"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/policies"
)

func gate(t *testing.T) *policycedar.Gate {
	t.Helper()
	g, err := policycedar.New(policies.FS)
	require.NoError(t, err)
	return g
}

func request(class workorder.WorkClass, a workorder.AutonomyLevel, risk, ceiling workorder.RiskLevel, f playbook.DiffFacts) playbook.GateRequest {
	return playbook.GateRequest{
		WorkOrder: workorder.WorkOrder{
			ID: "wo-1", WorkClass: class, AutonomyLevel: a,
			Policy: workorder.Policy{RiskCeiling: ceiling},
		},
		HeadSHA: "abc123",
		Risk:    playbook.RiskResult{Level: risk, Facts: f},
	}
}

// spec: S49-3
// spec: S114-3
// spec: S49-11
// spec: S114-11
func TestPolicies(t *testing.T) {
	tests := []struct {
		name    string
		req     playbook.GateRequest
		outcome playbook.GateOutcome
		ids     []string
	}{
		{"green lane: bugfix A3 low", request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow, playbook.DiffFacts{}),
			playbook.GateAllowLand, []string{"green-lane"}},
		{"green lane: dependency A4 low", request(workorder.ClassDependencyUpgrade, workorder.A4, workorder.RiskLow, workorder.RiskMedium, playbook.DiffFacts{}),
			playbook.GateAllowLand, []string{"green-lane"}},
		{"medium risk waits for a human", request(workorder.ClassBugfix, workorder.A3, workorder.RiskMedium, workorder.RiskMedium, playbook.DiffFacts{}),
			playbook.GateRequireHuman, nil},
		{"A2 waits for a human", request(workorder.ClassFeature, workorder.A2, workorder.RiskLow, workorder.RiskLow, playbook.DiffFacts{}),
			playbook.GateRequireHuman, nil},
		{"A3 above the feature ceiling waits for a human", request(workorder.ClassFeature, workorder.A3, workorder.RiskLow, workorder.RiskLow, playbook.DiffFacts{}),
			playbook.GateRequireHuman, nil},
		{"unknown risk level waits for a human", request(workorder.ClassBugfix, workorder.A3, "bogus", workorder.RiskLow, playbook.DiffFacts{}),
			playbook.GateRequireHuman, nil},
		{"forbidden path is denied even when green", request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow,
			playbook.DiffFacts{ForbiddenHits: []string{"infra/prod.tf"}}), playbook.GateDeny, []string{"forbidden-paths"}},
		{"weakened tests are denied", request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow,
			playbook.DiffFacts{TestsWeakened: 1}), playbook.GateDeny, []string{"tests-weakened"}},
		{"changed verification is denied", request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow,
			playbook.DiffFacts{VerificationChanged: true}), playbook.GateDeny, []string{"verification-changed"}},
		{"deny names every forbid that fired", request(workorder.ClassBugfix, workorder.A1, workorder.RiskHigh, workorder.RiskLow,
			playbook.DiffFacts{ForbiddenHits: []string{"a"}, TestsWeakened: 2}), playbook.GateDeny, []string{"forbidden-paths", "tests-weakened"}},
	}
	g := gate(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := g.Evaluate(context.Background(), tt.req)
			require.NoError(t, err)
			require.Equal(t, tt.outcome, d.Outcome, d.Reason)
			require.Equal(t, tt.ids, d.PolicyIDs)
			require.Equal(t, policycedar.Engine, d.Engine)
			require.Len(t, d.PolicyVersion, 12)
		})
	}
}

func TestForbiddenPathReasonNamesPaths(t *testing.T) {
	d, err := gate(t).Evaluate(context.Background(), request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow,
		playbook.DiffFacts{ForbiddenHits: []string{"infra/prod.tf", "secrets/x"}}))
	require.NoError(t, err)
	require.Equal(t, playbook.GateDeny, d.Outcome)
	require.Contains(t, d.Reason, "infra/prod.tf")
	require.Contains(t, d.Reason, "secrets/x")
}

// Parity: for every valid combination the Cedar green-lane decision equals the Go rule that is
// the default gate. A combination is valid when the autonomy level is within the class ceiling
// (the API rejects the others at creation); beyond the ceiling Cedar is stricter and requires a
// human, which is asserted separately.
func TestGreenLaneParityWithGoRule(t *testing.T) {
	g := gate(t)
	autonomies := []workorder.AutonomyLevel{workorder.A0, workorder.A1, workorder.A2, workorder.A3, workorder.A4}
	risks := []workorder.RiskLevel{workorder.RiskLow, workorder.RiskMedium, workorder.RiskHigh}
	var classes []workorder.WorkClass
	for c := range workorder.MaxAutonomy {
		classes = append(classes, c)
	}
	n := 0
	for _, class := range classes {
		for _, a := range autonomies {
			for _, assessed := range risks {
				for _, ceiling := range risks {
					req := request(class, a, assessed, ceiling, playbook.DiffFacts{})
					d, err := g.Evaluate(context.Background(), req)
					require.NoError(t, err)
					goGreen := workorder.GreenLaneEligible(a, assessed, ceiling)
					if a.Rank() <= workorder.MaxAutonomy[class].Rank() {
						n++
						require.Equal(t, goGreen, d.Outcome == playbook.GateAllowLand,
							"class=%s autonomy=%s risk=%s ceiling=%s: %s", class, a, assessed, ceiling, d.Reason)
					} else {
						require.Equal(t, playbook.GateRequireHuman, d.Outcome,
							"above class ceiling must wait for a human: class=%s autonomy=%s", class, a)
					}
					// the default (legacy) gate agrees with the Go rule by construction
					ld, _ := playbook.LegacyGate{}.Evaluate(context.Background(), req)
					require.Equal(t, goGreen, ld.Outcome == playbook.GateAllowLand)
				}
			}
		}
	}
	require.Greater(t, n, 100)
}

func TestLoadFailsClosed(t *testing.T) {
	_, err := policycedar.New(fstest.MapFS{})
	require.Error(t, err)
	_, err = policycedar.New(fstest.MapFS{"bad.cedar": {Data: []byte("permit (")}})
	require.ErrorContains(t, err, "bad.cedar")
	_, err = policycedar.New(fstest.MapFS{
		"a.cedar": {Data: []byte("@id(\"x\")\npermit (principal, action, resource);")},
		"b.cedar": {Data: []byte("@id(\"x\")\nforbid (principal, action, resource);")},
	})
	require.ErrorContains(t, err, "duplicate")
}

// A policy that errors at evaluation time (here: missing attribute) must never allow.
func TestEvaluationErrorRequiresHuman(t *testing.T) {
	g, err := policycedar.New(fstest.MapFS{"p.cedar": {Data: []byte(
		"@id(\"broken\")\npermit (principal, action, resource) when { resource.no_such_attr == 1 };\n" +
			"@id(\"always\")\npermit (principal, action, resource);")}})
	require.NoError(t, err)
	d, err := g.Evaluate(context.Background(), request(workorder.ClassBugfix, workorder.A3, workorder.RiskLow, workorder.RiskLow, playbook.DiffFacts{}))
	require.NoError(t, err)
	require.Equal(t, playbook.GateRequireHuman, d.Outcome)
	require.Contains(t, d.Reason, "evaluation error")
}
