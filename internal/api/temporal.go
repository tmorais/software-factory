package api

import (
	"context"
	"strings"

	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// TemporalRunner runs playbooks on Temporal. Workflow ID = Work Order ID, so a
// Work Order can never run twice concurrently.
type TemporalRunner struct {
	Client client.Client
	Config playbook.Config
}

func (t TemporalRunner) Start(ctx context.Context, wo workorder.WorkOrder) (string, error) {
	run, err := t.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        wo.ID,
		TaskQueue: playbook.TaskQueue,
		Memo:      map[string]any{"tenant": wo.Tenant, "class": wo.WorkClass},
	}, playbook.Workflow, playbook.Input{WorkOrder: wo, Config: t.Config})
	if err != nil {
		return "", err
	}
	return run.GetRunID(), nil
}

func (t TemporalRunner) Decide(ctx context.Context, id string, d playbook.HumanDecision) error {
	return t.Client.SignalWorkflow(ctx, id, "", playbook.SignalHumanDecision, d)
}

func (t TemporalRunner) State(ctx context.Context, id string) (playbook.State, error) {
	var st playbook.State
	v, err := t.Client.QueryWorkflow(ctx, id, "", playbook.QueryState)
	if err != nil {
		return st, err
	}
	return st, v.Get(&st)
}

// ListRuns reads recent workflow executions from Temporal visibility (newest first), at most limit.
// Workflow ID = Work Order ID, so the console joins them with the store by ID (ADR-0015).
func (t TemporalRunner) ListRuns(ctx context.Context, limit int) ([]RunInfo, error) {
	resp, err := t.Client.ListWorkflow(ctx, &workflowservice.ListWorkflowExecutionsRequest{
		Query:    "", // visibility default order is newest start first; ORDER BY is unsupported on some backends
		PageSize: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]RunInfo, 0, len(resp.Executions))
	for _, e := range resp.Executions {
		ri := RunInfo{
			WorkflowID: e.GetExecution().GetWorkflowId(),
			RunID:      e.GetExecution().GetRunId(),
			Status:     strings.ToUpper(strings.TrimPrefix(e.GetStatus().String(), "WORKFLOW_EXECUTION_STATUS_")),
		}
		if st := e.GetStartTime(); st != nil {
			ri.StartTime = st.AsTime().UTC()
		}
		if ct := e.GetCloseTime(); ct != nil && ct.AsTime().Unix() > 0 {
			c := ct.AsTime().UTC()
			ri.CloseTime = &c
		}
		out = append(out, ri)
	}
	return out, nil
}

// Health reports whether Temporal answers.
func (t TemporalRunner) Health(ctx context.Context) error {
	_, err := t.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}
