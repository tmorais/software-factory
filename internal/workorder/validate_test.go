package workorder

import (
	"strings"
	"testing"
)

func validDependencyUpgrade() WorkOrder {
	return WorkOrder{
		SchemaVersion: SchemaVersion,
		ID:            "wo-2026-000123",
		Tenant:        Tenant{Org: "payments", Team: "ledger", Project: "settlement-svc"},
		Target:        Target{Repo: "acme/settlement-svc", BaseBranch: "main"},
		WorkClass:     ClassDependencyUpgrade,
		AutonomyLevel: A3,
		Plan:          Plan{VerificationCommand: "make verify"},
		Policy:        Policy{RiskCeiling: RiskLow, Budget: Budget{Tier: "$", MaxUSD: 40}},
		Provenance:    Provenance{RequestedBy: SourceSignal, Principal: "agent://factory/upgrader@ledger"},
	}
}

func TestValidate_AcceptsValidPlaybookWorkOrder(t *testing.T) {
	if err := Validate(validDependencyUpgrade()); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestValidate_Rules(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*WorkOrder)
		want   string
	}{
		{"wrong schema", func(w *WorkOrder) { w.SchemaVersion = "v9" }, "schema_version"},
		{"bad id", func(w *WorkOrder) { w.ID = "123" }, "id must match"},
		{"missing tenant", func(w *WorkOrder) { w.Tenant.Team = "" }, "tenant"},
		{"bad repo", func(w *WorkOrder) { w.Target.Repo = "no-slash" }, "target.repo"},
		{"unknown class", func(w *WorkOrder) { w.WorkClass = "yolo" }, "not supported"},
		{"bad level", func(w *WorkOrder) { w.AutonomyLevel = "A9" }, "A0..A4"},
		{"bugfix above ceiling", func(w *WorkOrder) { w.WorkClass = ClassBugfix; w.AutonomyLevel = A4 }, "exceeds the charter ceiling A3"},
		// spec: S114-19
		{"refactor without intent", func(w *WorkOrder) { w.WorkClass = ClassRefactor; w.AutonomyLevel = A2 }, "intent_ref is required"},
		{"feature without intent", func(w *WorkOrder) { w.WorkClass = ClassFeature; w.AutonomyLevel = A1 }, "intent_ref is required"},
		{"feature above A2", func(w *WorkOrder) {
			w.WorkClass = ClassFeature
			w.AutonomyLevel = A3
			w.IntentRef = "aidlc/spaces/ledger/intents/x/"
			w.Plan.Units = []string{"u1"}
		}, "ceiling A2"},
		{"intent outside aidlc", func(w *WorkOrder) { w.IntentRef = "docs/x" }, "aidlc/spaces/"},
		{"no verification", func(w *WorkOrder) { w.Plan.VerificationCommand = " " }, "verification_command"},
		{"zero budget", func(w *WorkOrder) { w.Policy.Budget.MaxUSD = 0 }, "max_usd"},
		{"bad risk", func(w *WorkOrder) { w.Policy.RiskCeiling = "none" }, "risk_ceiling"},
		{"empty forbidden path", func(w *WorkOrder) { w.Policy.ForbiddenPaths = []string{""} }, "forbidden_paths"},
		{"bad source", func(w *WorkOrder) { w.Provenance.RequestedBy = "bot" }, "requested_by"},
		{"bad principal", func(w *WorkOrder) { w.Provenance.Principal = "root" }, "principal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wo := validDependencyUpgrade()
			tc.mutate(&wo)
			err := Validate(wo)
			if err == nil {
				t.Fatal("expected error")
			}
			if !IsValidationError(err) {
				t.Fatalf("expected ValidationError, got %T", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestValidate_ReportsAllProblems(t *testing.T) {
	err := Validate(WorkOrder{})
	ve, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if len(ve.Problems) < 8 {
		t.Fatalf("expected many problems, got %d: %v", len(ve.Problems), ve.Problems)
	}
}

func TestGreenLaneEligible(t *testing.T) {
	cases := []struct {
		level             AutonomyLevel
		assessed, ceiling RiskLevel
		want              bool
	}{
		{A3, RiskLow, RiskLow, true},
		{A4, RiskLow, RiskMedium, true},
		{A2, RiskLow, RiskLow, false},
		{A3, RiskMedium, RiskMedium, false},
		{A4, RiskMedium, RiskLow, false},
		{A3, "", RiskLow, false},
	}
	for _, c := range cases {
		if got := GreenLaneEligible(c.level, c.assessed, c.ceiling); got != c.want {
			t.Errorf("GreenLaneEligible(%s,%s,%s)=%v want %v", c.level, c.assessed, c.ceiling, got, c.want)
		}
	}
}
