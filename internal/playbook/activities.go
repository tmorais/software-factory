package playbook

import (
	"context"
	"fmt"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Ports are the external systems a playbook touches. Each has a production
// adapter planned in the build stack and a fake in internal/playbook/fakes.
type Ports struct {
	Kill   killswitch.Checker
	Agent  AgentRunner // Strands agent on AgentCore Runtime (ADR-0010)
	CI     CI          // Buildkite (ADR-0011)
	Risk   RiskScorer  // in-house risk service (P07)
	Lander Lander      // GitHub merge queue (ADR-0008)
	Audit  AuditSink   // Firehose → S3 Object Lock (P09)
	Store  workorder.Store
	Gate   PolicyGate // policy gate (P09, ADR-0003); nil means LegacyGate (Go rules)
}

// PolicyGate decides whether a change may land without a human. Implementations must fail
// closed: an error means the gate could not decide, and the activity then requires a human.
type PolicyGate interface {
	Evaluate(ctx context.Context, req GateRequest) (GateDecision, error)
}

// LegacyGate is the default gate: the in-code green-lane rule (workorder.GreenLaneEligible).
type LegacyGate struct{}

func (LegacyGate) Evaluate(_ context.Context, req GateRequest) (GateDecision, error) {
	d := GateDecision{Engine: "go", Outcome: GateRequireHuman}
	if workorder.GreenLaneEligible(req.WorkOrder.AutonomyLevel, req.Risk.Level, req.WorkOrder.Policy.RiskCeiling) {
		d.Outcome = GateAllowLand
	}
	return d, nil
}

type AgentRunner interface {
	Run(ctx context.Context, req AgentRequest) (AgentResult, error)
	AutoFix(ctx context.Context, req AutoFixRequest) (AgentResult, error)
}
type CI interface {
	Checks(ctx context.Context, wo workorder.WorkOrder, headSHA string) (ChecksResult, error)
}
type RiskScorer interface {
	Score(ctx context.Context, req RiskRequest) (RiskResult, error)
}
type Lander interface {
	Land(ctx context.Context, req LandRequest) (LandResult, error)
}
type AuditSink interface {
	Emit(ctx context.Context, ev AuditEvent) error
}

// Activities binds Ports to Temporal activities. Register with worker.RegisterActivity(&Activities{...}).
type Activities struct {
	P Ports
}

// KillCheckResult is returned by CheckKillSwitch.
type KillCheckResult struct {
	Killed bool   `json:"killed"`
	Reason string `json:"reason,omitempty"`
}

func (a *Activities) CheckKillSwitch(ctx context.Context, workClass string) (KillCheckResult, error) {
	killed, reason, err := a.P.Kill.Killed(ctx, workClass)
	if err != nil {
		// Fail closed but do not retry forever: report killed with the reason.
		return KillCheckResult{Killed: true, Reason: fmt.Sprintf("%s: %v", reason, err)}, nil
	}
	return KillCheckResult{Killed: killed, Reason: reason}, nil
}

func (a *Activities) RunAgent(ctx context.Context, req AgentRequest) (AgentResult, error) {
	return a.P.Agent.Run(ctx, req)
}

func (a *Activities) AutoFix(ctx context.Context, req AutoFixRequest) (AgentResult, error) {
	return a.P.Agent.AutoFix(ctx, req)
}

func (a *Activities) RunChecks(ctx context.Context, wo workorder.WorkOrder, headSHA string) (ChecksResult, error) {
	return a.P.CI.Checks(ctx, wo, headSHA)
}

func (a *Activities) ScoreRisk(ctx context.Context, req RiskRequest) (RiskResult, error) {
	return a.P.Risk.Score(ctx, req)
}

// EvaluateGate runs the policy gate. It never returns an error: a gate that cannot decide yields
// require-human (fail closed, never allow), with the cause in Reason.
func (a *Activities) EvaluateGate(ctx context.Context, req GateRequest) (GateDecision, error) {
	gate := a.P.Gate
	if gate == nil {
		gate = LegacyGate{}
	}
	d, err := gate.Evaluate(ctx, req)
	if err != nil {
		return GateDecision{Outcome: GateRequireHuman, Engine: d.Engine, Reason: "policy gate failed, human required: " + err.Error()}, nil
	}
	switch d.Outcome {
	case GateAllowLand, GateRequireHuman, GateDeny:
	default:
		return GateDecision{Outcome: GateRequireHuman, Engine: d.Engine, Reason: fmt.Sprintf("policy gate returned unknown outcome %q, human required", d.Outcome)}, nil
	}
	return d, nil
}

func (a *Activities) Land(ctx context.Context, req LandRequest) (LandResult, error) {
	return a.P.Lander.Land(ctx, req)
}

func (a *Activities) EmitAudit(ctx context.Context, ev AuditEvent) error {
	return a.P.Audit.Emit(ctx, ev)
}

func (a *Activities) UpdateStatus(ctx context.Context, u StatusUpdate) error {
	return a.P.Store.SetStatus(ctx, u.WorkOrderID, u.Status, u.RunID)
}
