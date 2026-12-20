package api

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/workorder"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

// describeClient answers DescribeWorkflowExecution from a script: first the transient answers, then the last.
type describeClient struct {
	client.Client
	answers []error // nil entry = the workflow exists
	calls   int
}

func (c *describeClient) DescribeWorkflowExecution(_ context.Context, id, _ string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	i := min(c.calls, len(c.answers)-1)
	c.calls++
	if err := c.answers[i]; err != nil {
		return nil, err
	}
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{
		Execution: &commonpb.WorkflowExecution{WorkflowId: id, RunId: "run-7"}}}, nil
}

// spec: S109-6
// spec: S160-2
func TestTemporalFindRun(t *testing.T) {
	notFound := serviceerror.NewNotFound("no workflow")
	for _, tc := range []struct {
		name    string
		answers []error
		wantRun string
		found   bool
		wantErr bool
	}{
		{"exists", []error{nil}, "run-7", true, false},
		{"absent", []error{notFound}, "", false, false},
		{"transport failure is not absence", []error{errors.New("unavailable")}, "", false, true},
		{"deadline is not absence", []error{context.DeadlineExceeded}, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, found, err := TemporalRunner{Client: &describeClient{answers: tc.answers}}.FindRun(context.Background(), "wo-1")
			require.Equal(t, tc.wantRun, run)
			require.Equal(t, tc.found, found)
			require.Equal(t, tc.wantErr, err != nil)
		})
	}

	// Transient absence then presence: the caller sees each answer as it is, and a later lookup settles it.
	c := &describeClient{answers: []error{notFound, nil}}
	r := TemporalRunner{Client: c}
	_, found, err := r.FindRun(context.Background(), "wo-1")
	require.NoError(t, err)
	require.False(t, found)
	run, found, err := r.FindRun(context.Background(), "wo-1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "run-7", run)
}

type failedStartClient struct {
	client.Client
	err error
}

func (c failedStartClient) ExecuteWorkflow(context.Context, client.StartWorkflowOptions, any, ...any) (client.WorkflowRun, error) {
	return nil, c.err
}

func temporalStartError(err error) error {
	_, got := (TemporalRunner{Client: failedStartClient{err: err}}).Start(context.Background(), workorder.WorkOrder{ID: "wo-1"})
	return got
}

// spec: S109-6
// spec: S160-2
// spec: S180-1
func TestTemporalStartErrors(t *testing.T) {
	for _, err := range []error{
		serviceerror.NewInvalidArgument("bad"),
		serviceerror.NewNamespaceNotFound("ns"),
		serviceerror.NewPermissionDenied("no", ""),
		context.DeadlineExceeded,
		context.Canceled,
		serviceerror.NewUnavailable("down"),
		errors.New("connection reset"),
	} {
		got := temporalStartError(err)
		require.ErrorIs(t, got, err)
		require.NotErrorIs(t, got, ErrStartRefused)
	}
}
