package playbook_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	policycedar "github.com/tmorais/software-factory/internal/policy/cedar"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/policies"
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

// spec: S49-10
// spec: S114-10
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
	require.Contains(t, h.auditTypes(), "land.completed")
	for _, e := range h.audit.Events {
		if e.Type == "land.completed" {
			require.Contains(t, e.Attrs, "slot_wait_ms")
			require.Contains(t, e.Attrs, "land_ms")
			require.Equal(t, st.MergeSHA, e.Attrs["merge_sha"])
		}
	}
}

func TestA0ShadowNeverOpensPR(t *testing.T) {
	w := wo(workorder.A0)
	h := newHarness(t, w, playbook.Ports{})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusShadowCompleted, st.Status)
	require.Zero(t, st.PRNumber)
	require.Contains(t, st.Branch, "shadow/")
}

// spec: S49-5
// spec: S114-5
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

// spec: S49-10
// spec: S114-10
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

type stubGate struct {
	d   playbook.GateDecision
	err error
}

func (g stubGate) Evaluate(context.Context, playbook.GateRequest) (playbook.GateDecision, error) {
	return g.d, g.err
}

type factsRisk struct{ facts playbook.DiffFacts }

func (r factsRisk) Score(context.Context, playbook.RiskRequest) (playbook.RiskResult, error) {
	return playbook.RiskResult{Level: workorder.RiskLow, Score: 0.1, Facts: r.facts}, nil
}

func cedarGate(t *testing.T) playbook.PolicyGate {
	t.Helper()
	g, err := policycedar.New(policies.FS)
	require.NoError(t, err)
	return g
}

func gateEvent(t *testing.T, h *harness) playbook.AuditEvent {
	t.Helper()
	for _, e := range h.audit.Events {
		if e.Type == "gate.decided" {
			return e
		}
	}
	require.Fail(t, "no gate.decided audit event")
	return playbook.AuditEvent{}
}

func TestCedarGateGreenLaneRecordsPolicyIDs(t *testing.T) {
	w := wo(workorder.A3)
	h := newHarness(t, w, playbook.Ports{Gate: cedarGate(t)})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, "policy", st.Approver)
	ev := gateEvent(t, h)
	require.Equal(t, "allow-land", ev.Attrs["outcome"])
	require.Equal(t, "green-lane", ev.Attrs["policy_ids"])
	require.Equal(t, "cedar-go", ev.Attrs["engine"])
	require.NotEmpty(t, ev.Attrs["policy_version"])
	require.Contains(t, h.auditTypes(), "gate.green-lane")
}

func TestCedarGateDeniesForbiddenPathEvenOnGreenLane(t *testing.T) {
	w := wo(workorder.A4)
	h := newHarness(t, w, playbook.Ports{Gate: cedarGate(t),
		Risk: factsRisk{playbook.DiffFacts{ForbiddenHits: []string{"infra/prod/main.tf"}}}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Contains(t, st.Reason, "forbidden-paths")
	require.Empty(t, st.MergeSHA)
	ev := gateEvent(t, h)
	require.Equal(t, "deny", ev.Attrs["outcome"])
	require.Equal(t, "forbidden-paths", ev.Attrs["policy_ids"])
	require.NotContains(t, h.auditTypes(), "gate.green-lane")
}

func TestCedarGateRequireHumanWaitsForSignal(t *testing.T) {
	w := wo(workorder.A2)
	h := newHarness(t, w, playbook.Ports{Gate: cedarGate(t)})
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(playbook.SignalHumanDecision, playbook.HumanDecision{Approve: true, By: "alice"})
	}, time.Hour)
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, "alice", st.Approver)
	require.Equal(t, "require-human", gateEvent(t, h).Attrs["outcome"])
}

func TestGateErrorFailsClosedToHuman(t *testing.T) {
	w := wo(workorder.A4)
	h := newHarness(t, w, playbook.Ports{Gate: stubGate{err: errors.New("boom")}})
	st := h.run(t, w) // no human signal: times out, never lands
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.Contains(t, st.Reason, "no human decision")
	ev := gateEvent(t, h)
	require.Equal(t, "require-human", ev.Attrs["outcome"])
	require.Contains(t, ev.Attrs["reason"], "boom")
}

func TestGateUnknownOutcomeFailsClosedToHuman(t *testing.T) {
	w := wo(workorder.A4)
	h := newHarness(t, w, playbook.Ports{Gate: stubGate{d: playbook.GateDecision{Outcome: "maybe"}}})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusRejected, st.Status)
	require.NotContains(t, h.auditTypes(), "gate.green-lane")
}

func TestDefaultGateIsLegacyRule(t *testing.T) {
	w := wo(workorder.A3)
	h := newHarness(t, w, playbook.Ports{}) // Gate nil
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, "go", gateEvent(t, h).Attrs["engine"])
}
