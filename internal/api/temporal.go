package api

import (
	"context"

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
