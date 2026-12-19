package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Model Temporal's queue membership without running a workflow or any adapters.
type admissionClient struct {
	client.Client
	queues             map[string][]string
	missing            enumspb.TaskQueueType
	stale, unavailable bool
	starts             []string
	probes             int
}

func (c *admissionClient) DescribeTaskQueue(_ context.Context, queue string, kind enumspb.TaskQueueType) (*workflowservice.DescribeTaskQueueResponse, error) {
	c.probes++
	if c.unavailable {
		return nil, errors.New("unavailable")
	}
	desc := &workflowservice.DescribeTaskQueueResponse{}
	if kind == c.missing {
		return desc, nil
	}
	for _, name := range c.queues[queue] {
		at := timestamppb.Now()
		if c.stale {
			at = timestamppb.New(time.Unix(1, 0))
		}
		desc.Pollers = append(desc.Pollers, &taskqueuepb.PollerInfo{Identity: name, LastAccessTime: at})
	}
	return desc, nil
}

type admissionRun struct{ client.WorkflowRun }

func (admissionRun) GetRunID() string { return "test-run" }
func (c *admissionClient) ExecuteWorkflow(_ context.Context, opts client.StartWorkflowOptions, _ interface{}, _ ...interface{}) (client.WorkflowRun, error) {
	c.starts = append(c.starts, opts.TaskQueue)
	return admissionRun{}, nil
}

func TestWorkerAdmission(t *testing.T) {
	real := AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, LocalModel: true}
	fake := real
	fake.CI = "fake" // Even a worker sharing the real store and audit sink is ineligible.
	require.Equal(t, []string{playbook.TaskQueue}, fake.WorkerQueues())
	require.NotEqual(t, playbook.TaskQueue, selfHostingQueue)
	require.Contains(t, selfHostingQueue, "-v2") // spec 159: v1 pollers lack the runtime checks and must not count
	// spec: S109-4
	// spec: S159-1
	for name, mutate := range map[string]func(*AdapterModes){
		"token-only": func(m *AdapterModes) { m.GitHubAuth = "github-token" },
		"no otlp":    func(m *AdapterModes) { m.OTLP = false },
		"no model":   func(m *AdapterModes) { m.LocalModel = false },
	} {
		m := real
		mutate(&m)
		require.Equal(t, []string{playbook.TaskQueue}, m.WorkerQueues(), name)
	}
	for _, tc := range []struct {
		name                                                          string
		combined, realWorker, fakeWorker, sandbox, stale, unavailable bool
		missing                                                       enumspb.TaskQueueType
		wantQueue                                                     string
	}{
		// spec: S64-4
		{name: "API only"},
		{name: "split fake only", fakeWorker: true},
		{name: "missing workflow", realWorker: true, missing: enumspb.TASK_QUEUE_TYPE_WORKFLOW},
		{name: "missing activity", realWorker: true, missing: enumspb.TASK_QUEUE_TYPE_ACTIVITY},
		{name: "old pollers", realWorker: true, stale: true},
		{name: "describe error", realWorker: true, unavailable: true},
		// spec: S64-5
		{name: "combined", combined: true, wantQueue: selfHostingQueue},
		{name: "split real", realWorker: true, wantQueue: selfHostingQueue},
		{name: "mixed", realWorker: true, fakeWorker: true, wantQueue: selfHostingQueue},
		{name: "combined with fake peer", combined: true, fakeWorker: true, wantQueue: selfHostingQueue},
		// spec: S64-3
		{name: "split sandbox", fakeWorker: true, sandbox: true, unavailable: true, wantQueue: playbook.TaskQueue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, store := newServer()
			s.Adapters = real
			c := &admissionClient{queues: map[string][]string{}, missing: tc.missing, stale: tc.stale, unavailable: tc.unavailable}
			s.Runner = TemporalRunner{Client: c}
			register := func(name string, m AdapterModes) {
				for _, queue := range m.WorkerQueues() {
					c.queues[queue] = append(c.queues[queue], name)
				}
			}
			if tc.combined {
				register("local", s.Adapters)
			}
			if tc.realWorker {
				register("remote", real)
			}
			if tc.fakeWorker {
				register("fake", fake)
			}
			require.NotContains(t, c.queues[selfHostingQueue], "fake")
			var wo workorder.WorkOrder
			require.NoError(t, json.Unmarshal(example(t), &wo))
			wo.Target.Repo = "TMorais/Software-Factory"
			if tc.sandbox {
				wo.Target.Repo = "tmorais/factory-sandbox"
			}
			body, err := json.Marshal(wo)
			require.NoError(t, err)
			rr := do(s.Handler(), "POST", "/v1/workorders", body)
			_, err = store.Get(context.Background(), wo.ID)
			if tc.wantQueue == "" {
				require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
				require.Contains(t, rr.Body.String(), "ci=container")
				require.ErrorIs(t, err, workorder.ErrNotFound)
				require.Empty(t, c.starts)
				return
			}
			require.NoError(t, err)
			require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
			require.Equal(t, []string{tc.wantQueue}, c.starts)
			require.NotEmpty(t, c.queues[tc.wantQueue])
			if tc.sandbox {
				require.Zero(t, c.probes)
			} else {
				require.Equal(t, 2, c.probes)
			}
		})
	}
}
