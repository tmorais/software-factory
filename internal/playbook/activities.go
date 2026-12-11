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

func (a *Activities) Land(ctx context.Context, req LandRequest) (LandResult, error) {
	return a.P.Lander.Land(ctx, req)
}

func (a *Activities) EmitAudit(ctx context.Context, ev AuditEvent) error {
	return a.P.Audit.Emit(ctx, ev)
}

func (a *Activities) UpdateStatus(ctx context.Context, u StatusUpdate) error {
	return a.P.Store.SetStatus(ctx, u.WorkOrderID, u.Status, u.RunID)
}
