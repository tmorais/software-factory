package playbook_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

type harness struct {
	env   *testsuite.TestWorkflowEnvironment
	audit *fakes.Audit
	store *workorder.MemoryStore
}

func newHarness(t *testing.T, wo workorder.WorkOrder, p playbook.Ports) *harness {
	t.Helper()
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	h := &harness{env: env, audit: &fakes.Audit{}, store: workorder.NewMemoryStore()}
	if p.Kill == nil {
		p.Kill = killswitch.Static{}
	}
	if p.Agent == nil {
		p.Agent = &fakes.Agent{CostUSD: 5}
	}
	if p.CI == nil {
		p.CI = &fakes.CI{}
	}
	if p.Risk == nil {
		p.Risk = fakes.Risk{Level: workorder.RiskLow}
	}
	if p.Lander == nil {
		p.Lander = fakes.Lander{}
	}
	p.Audit, p.Store = h.audit, h.store
	_, err := h.store.Create(t.Context(), wo)
	require.NoError(t, err)
	env.RegisterWorkflow(playbook.Workflow)
	env.RegisterActivity(&playbook.Activities{P: p})
	return h
}

func (h *harness) run(t *testing.T, wo workorder.WorkOrder) playbook.State {
	t.Helper()
	h.env.ExecuteWorkflow(playbook.Workflow, playbook.Input{WorkOrder: wo, Config: playbook.DefaultConfig()})
	require.True(t, h.env.IsWorkflowCompleted())
	require.NoError(t, h.env.GetWorkflowError())
	var st playbook.State
	require.NoError(t, h.env.GetWorkflowResult(&st))
	rec, err := h.store.Get(t.Context(), wo.ID)
	require.NoError(t, err)
	require.Equal(t, st.Status, rec.Status, "store mirrors workflow status")
	return st
}

func (h *harness) auditTypes() []string {
	var out []string
	for _, e := range h.audit.Events {
		out = append(out, e.Type)
	}
	return out
}

func wo(level workorder.AutonomyLevel) workorder.WorkOrder {
	return workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            "wo-2026-000001",
		Tenant:        workorder.Tenant{Org: "payments", Team: "ledger", Project: "settlement-svc"},
		Target:        workorder.Target{Repo: "acme/settlement-svc", BaseBranch: "main"},
		WorkClass:     workorder.ClassDependencyUpgrade,
		AutonomyLevel: level,
		Plan:          workorder.Plan{VerificationCommand: "make verify"},
		Policy:        workorder.Policy{RiskCeiling: workorder.RiskLow, Budget: workorder.Budget{MaxUSD: 40}},
		Provenance:    workorder.Provenance{RequestedBy: workorder.SourceSignal, Principal: "agent://factory/upgrader@ledger"},
	}
}

func TestA3LowRiskLandsThroughGreenLane(t *testing.T) {
	w := wo(workorder.A3)
	h := newHarness(t, w, playbook.Ports{CI: &fakes.CI{FailFirst: 1}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, "policy", st.Approver)
	require.Equal(t, 1, st.AutoFixes)
	require.NotEmpty(t, st.MergeSHA)
	require.InDelta(t, 10.0, st.SpentUSD, 0.001)
	require.Contains(t, h.auditTypes(), "gate.green-lane")
	require.Contains(t, h.auditTypes(), "workorder.landed")
}

func TestA0ShadowNeverOpensPR(t *testing.T) {
	w := wo(workorder.A0)
	h := newHarness(t, w, playbook.Ports{})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusShadowCompleted, st.Status)
	require.Zero(t, st.PRNumber)
	require.Contains(t, st.Branch, "shadow/")
}

func TestGlobalKillSwitchHaltsBeforeAgent(t *testing.T) {
	w := wo(workorder.A4)
	h := newHarness(t, w, playbook.Ports{Kill: killswitch.Static{Global: true}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, "before agent")
	require.Zero(t, st.SpentUSD)
}

func TestBudgetStopsAutoFixLoop(t *testing.T) {
	w := wo(workorder.A3)
	w.Policy.Budget.MaxUSD = 12
	h := newHarness(t, w, playbook.Ports{CI: &fakes.CI{FailFirst: 10}, Agent: &fakes.Agent{CostUSD: 5}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Contains(t, st.Reason, "budget exceeded")
	require.Equal(t, 2, st.AutoFixes)
}

func TestA1DoesNotAutoFix(t *testing.T) {
	w := wo(workorder.A1)
	h := newHarness(t, w, playbook.Ports{CI: &fakes.CI{FailFirst: 1}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusFailed, st.Status)
	require.Zero(t, st.AutoFixes)
}

func TestAutoFixGivesUpAfterMaxAttempts(t *testing.T) {
	w := wo(workorder.A3)
	w.Policy.Budget.MaxUSD = 1000
	h := newHarness(t, w, playbook.Ports{CI: &fakes.CI{FailFirst: 99}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusFailed, st.Status)
	require.Equal(t, playbook.DefaultConfig().MaxAutoFixAttempts, st.AutoFixes)
}

func TestMediumRiskWaitsForHumanThenLands(t *testing.T) {
	w := wo(workorder.A3)
	w.Policy.RiskCeiling = workorder.RiskMedium
	h := newHarness(t, w, playbook.Ports{Risk: fakes.Risk{Level: workorder.RiskMedium}})
	h.env.RegisterDelayedCallback(func() {
		var mid playbook.State
		v, err := h.env.QueryWorkflow(playbook.QueryState)
		require.NoError(t, err)
		require.NoError(t, v.Get(&mid))
		require.Equal(t, workorder.StatusAwaitingHuman, mid.Status)
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "thiago"})
	}, time.Hour)
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, "thiago", st.Approver)
}

func TestHumanRejection(t *testing.T) {
	w := wo(workorder.A2)
	h := newHarness(t, w, playbook.Ports{})
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: false, By: "reviewer", Reason: "touches settlement math"})
	}, time.Minute)
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Contains(t, st.Reason, "touches settlement math")
}

func TestHumanGateTimesOut(t *testing.T) {
	w := wo(workorder.A2)
	h := newHarness(t, w, playbook.Ports{})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Contains(t, st.Reason, "no human decision")
}
