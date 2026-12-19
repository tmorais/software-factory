package playbook

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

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
	// ChecksForUpdate returns red only for local verification or confirmed required
	// failures on this PR. Inconclusive verification must return an error.
	ChecksForUpdate(ctx context.Context, req LandRequest, headSHA string) (ChecksResult, error)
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
	// OnStatus, when set, observes every Work Order status transition (OTel counter, ADR-0019).
	OnStatus func(ctx context.Context, status string)
	// OnTerminal, when set, observes a Work Order reaching a terminal status with the time since
	// its creation (OTel duration histogram, ADR-0015). Activities may read the wall clock.
	OnTerminal func(ctx context.Context, status, workClass string, sinceCreated time.Duration)
}

// span starts a child of the Temporal activity span (global tracer: no-op unless telemetry is on).
func span(ctx context.Context, name string, wo string) (context.Context, trace.Span) {
	ctx, sp := otel.Tracer("github.com/tmorais/software-factory/playbook").Start(ctx, name)
	if wo != "" {
		sp.SetAttributes(attribute.String("factory.work_order", wo))
	}
	return ctx, sp
}

// end records err on the span and closes it.
func end(sp trace.Span, err error) {
	if err != nil {
		sp.RecordError(err)
		sp.SetStatus(codes.Error, err.Error())
	}
	sp.End()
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

// CheckSelfHostingKill reads the self-hosting flag for the Work Order's target repo (spec 71).
// A checker without per-repo support governs no repo, so it never kills here.
func (a *Activities) CheckSelfHostingKill(ctx context.Context, repo string) (KillCheckResult, error) {
	tc, ok := a.P.Kill.(killswitch.TargetChecker)
	if !ok {
		return KillCheckResult{}, nil
	}
	killed, reason, err := tc.KilledForRepo(ctx, repo)
	if err != nil {
		return KillCheckResult{Killed: true, Reason: fmt.Sprintf("%s: %v", reason, err)}, nil
	}
	return KillCheckResult{Killed: killed, Reason: reason}, nil
}

func (a *Activities) RunAgent(ctx context.Context, req AgentRequest) (res AgentResult, err error) {
	ctx, sp := span(ctx, "factory.agent.run", req.WorkOrder.ID)
	defer func() { end(sp, err) }()
	return a.P.Agent.Run(ctx, req)
}

func (a *Activities) AutoFix(ctx context.Context, req AutoFixRequest) (res AgentResult, err error) {
	ctx, sp := span(ctx, "factory.agent.autofix", req.WorkOrder.ID)
	defer func() { end(sp, err) }()
	return a.P.Agent.AutoFix(ctx, req)
}

func (a *Activities) RunChecks(ctx context.Context, wo workorder.WorkOrder, headSHA string) (res ChecksResult, err error) {
	ctx, sp := span(ctx, "factory.ci.checks", wo.ID)
	defer func() { end(sp, err) }()
	return a.P.CI.Checks(ctx, wo, headSHA)
}

func (a *Activities) ScoreRisk(ctx context.Context, req RiskRequest) (res RiskResult, err error) {
	ctx, sp := span(ctx, "factory.risk.score", req.WorkOrder.ID)
	defer func() { end(sp, err) }()
	return a.P.Risk.Score(ctx, req)
}

// EvaluateGate runs the policy gate. It never returns an error: a gate that cannot decide yields
// require-human (fail closed, never allow), with the cause in Reason.
func (a *Activities) EvaluateGate(ctx context.Context, req GateRequest) (GateDecision, error) {
	ctx, sp := span(ctx, "factory.gate.evaluate", req.WorkOrder.ID)
	defer sp.End()
	gate := a.P.Gate
	if gate == nil {
		gate = LegacyGate{}
	}
	d, err := gate.Evaluate(ctx, req)
	sp.SetAttributes(attribute.String("factory.gate.outcome", string(d.Outcome)), attribute.String("factory.gate.engine", d.Engine))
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

func (a *Activities) Land(ctx context.Context, req LandRequest) (res LandResult, err error) {
	ctx, sp := span(ctx, "factory.land", req.WorkOrder.ID)
	defer func() { end(sp, err) }()
	return a.P.Lander.Land(ctx, req)
}

func (a *Activities) EmitAudit(ctx context.Context, ev AuditEvent) error {
	return a.P.Audit.Emit(ctx, ev)
}

func (a *Activities) UpdateStatus(ctx context.Context, u StatusUpdate) error {
	if a.OnStatus != nil {
		a.OnStatus(ctx, string(u.Status))
	}
	// Record the duration only on a real transition into a terminal status: a Temporal retry
	// of this activity finds the Work Order already terminal and must not observe it again.
	// An unreadable previous record skips the observation (SetStatus below reports the error).
	observe := false
	if a.OnTerminal != nil && u.Status.Terminal() {
		if prev, err := a.P.Store.Get(ctx, u.WorkOrderID); err == nil {
			observe = !prev.Status.Terminal() && !prev.WorkOrder.CreatedAt.IsZero()
		}
	}
	if err := a.P.Store.SetStatus(ctx, u.WorkOrderID, u.Status, u.RunID); err != nil {
		return err
	}
	if observe {
		if rec, err := a.P.Store.Get(ctx, u.WorkOrderID); err == nil && !rec.WorkOrder.CreatedAt.IsZero() {
			a.OnTerminal(ctx, string(u.Status), string(rec.WorkOrder.WorkClass), time.Since(rec.WorkOrder.CreatedAt))
		}
	}
	return nil
}
