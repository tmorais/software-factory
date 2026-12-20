package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	enumspb "go.temporal.io/api/enums/v1"

	"go.temporal.io/api/serviceerror"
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

const selfHostingQueue = playbook.TaskQueue + "-self-hosting-v2" // v2: eligibility now includes App auth, OTLP and agent model evidence (spec 159); v1 pollers are never counted

// WorkerQueues isolates both workflow tasks and activities (which inherit the
// workflow queue). Real workers continue to serve ordinary targets too.
func (m AdapterModes) WorkerQueues() []string {
	queues := []string{playbook.TaskQueue}
	if len(m.missingForSelfHosting()) == 0 {
		queues = append(queues, selfHostingQueue)
	}
	return queues
}

func queueFor(repo string) string {
	if isSelfTarget(repo) {
		return selfHostingQueue
	}
	return playbook.TaskQueue
}

// SelfHostingReady checks both task types because the API and worker may run
// separately. Temporal retains old pollers after shutdown. Allow 75s
// for a 60s long poll plus renewal jitter. Queue isolation outlives this check.
func (t TemporalRunner) SelfHostingReady(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, kind := range []enumspb.TaskQueueType{enumspb.TASK_QUEUE_TYPE_WORKFLOW, enumspb.TASK_QUEUE_TYPE_ACTIVITY} {
		desc, err := t.Client.DescribeTaskQueue(ctx, selfHostingQueue, kind)
		if err != nil {
			return false
		}
		ready := false
		for _, poller := range desc.GetPollers() {
			if age := time.Since(poller.GetLastAccessTime().AsTime()); age >= 0 && age < 75*time.Second {
				ready = true
				break
			}
		}
		if !ready {
			return false
		}
	}
	return true
}

func (t TemporalRunner) Start(ctx context.Context, wo workorder.WorkOrder) (string, error) {
	run, err := t.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        wo.ID,
		TaskQueue: queueFor(wo.Target.Repo),
		Memo:      map[string]any{"tenant": wo.Tenant, "class": wo.WorkClass},
	}, playbook.Workflow, playbook.Input{WorkOrder: wo, Config: t.Config})
	if err != nil {
		return "", classifyStart(err)
	}
	return run.GetRunID(), nil
}

// classifyStart marks the Temporal errors that prove no workflow was created. Timeouts, cancellation,
// unavailability and anything unrecognised stay uncertain.
func classifyStart(err error) error {
	// The SDK retries StartWorkflowExecution and returns only the last attempt's error, so a committed
	// first attempt can be followed by a refused retry (PermissionDenied, NamespaceNotFound). Only a
	// request-intrinsic refusal, which every attempt would have shared, proves no run was created.
	var invalid *serviceerror.InvalidArgument
	if errors.As(err, &invalid) {
		return fmt.Errorf("%w: %w", ErrStartRefused, err)
	}
	return err
}

// FindRun reports the current run of the workflow whose ID is the Work Order ID. Absence is
// (_, false, nil); any other failure is an error, never "not found".
func (t TemporalRunner) FindRun(ctx context.Context, id string) (string, bool, error) {
	desc, err := t.Client.DescribeWorkflowExecution(ctx, id, "")
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return desc.GetWorkflowExecutionInfo().GetExecution().GetRunId(), true, nil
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
