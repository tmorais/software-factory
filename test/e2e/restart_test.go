//go:build compose

package e2e

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

func restartProject(t *testing.T) func(*testing.T, ...string) string {
	project := "sf63-" + strings.ToLower(rand.Text())
	override := filepath.Join(t.TempDir(), "ports.yml")
	require.NoError(t, os.WriteFile(override, []byte(`services:
  postgres:
    ports: !override ["127.0.0.1::5432"]
  temporal:
    ports: !override ["127.0.0.1::7233", "127.0.0.1::8233"]
`), 0600))
	compose := func(t *testing.T, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		base := []string{"compose", "--env-file", "/dev/null", "-p", project,
			"-f", "../../deploy/local/docker-compose.yml", "-f", override}
		cmd := exec.CommandContext(ctx, "docker", append(base, args...)...)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		require.NoError(t, err, "%v", args)
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { compose(t, "down", "-v") })
	return compose
}

// spec: S63-1
// spec: S49-1
// spec: S114-1
func TestTemporalRestart(t *testing.T) {
	compose := restartProject(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	body, err := os.ReadFile("../../examples/workorders/dependency-upgrade.json")
	require.NoError(t, err)
	var wo workorder.WorkOrder
	require.NoError(t, json.Unmarshal(body, &wo))
	wo.AutonomyLevel = workorder.A2
	store := workorder.NewMemoryStore()
	_, err = store.Create(ctx, wo)
	require.NoError(t, err)
	kill := killswitch.NewOpenFeatureChecker(flags(t, false))
	start := func(t *testing.T) client.Client {
		compose(t, "up", "-d", "--wait", "temporal")
		tc, err := client.Dial(client.Options{HostPort: compose(t, "port", "temporal", "7233")})
		require.NoError(t, err)
		t.Cleanup(tc.Close)
		w := worker.New(tc, playbook.TaskQueue, worker.Options{})
		w.RegisterWorkflow(playbook.Workflow)
		w.RegisterActivity(&playbook.Activities{P: playbook.Ports{
			Kill: kill, Agent: &fakes.Agent{}, CI: &fakes.CI{}, Risk: fakes.Risk{Level: workorder.RiskLow},
			Lander: fakes.Lander{}, Audit: &fakes.Audit{}, Store: store,
		}})
		require.NoError(t, w.Start())
		t.Cleanup(w.Stop)
		return tc
	}
	var runID string
	checkGate := func(t *testing.T, tc client.Client) {
		q, err := tc.QueryWorkflow(ctx, wo.ID, runID, playbook.QueryState)
		require.NoError(t, err)
		var state playbook.State
		require.NoError(t, q.Get(&state))
		require.Equal(t, workorder.StatusAwaitingHuman, state.Status)
		t.Logf("run %s: %s", runID, state.Status)
	}
	if !t.Run("before", func(t *testing.T) {
		tc := start(t)
		run, err := tc.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: wo.ID, TaskQueue: playbook.TaskQueue},
			playbook.Workflow, playbook.Input{WorkOrder: wo, Config: playbook.DefaultConfig()})
		require.NoError(t, err)
		runID = run.GetRunID()
		history := tc.GetWorkflowHistory(ctx, wo.ID, runID, true, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for history.HasNext() {
			event, err := history.Next()
			require.NoError(t, err)
			if timer := event.GetTimerStartedEventAttributes(); timer != nil {
				require.Equal(t, 72*time.Hour, timer.GetStartToFireTimeout().AsDuration())
				checkGate(t, tc)
				return
			}
		}
		t.Fatal("workflow closed before gate timer")
	}) {
		return
	}
	compose(t, "down")
	tc := start(t)
	checkGate(t, tc)
	require.NoError(t, tc.SignalWorkflow(ctx, wo.ID, runID, playbook.SignalHumanDecision,
		playbook.HumanDecision{Approve: true, By: "reviewer"}))
	var result playbook.State
	require.NoError(t, tc.GetWorkflow(ctx, wo.ID, runID).Get(ctx, &result))
	require.Equal(t, workorder.StatusLanded, result.Status)
	require.Equal(t, "reviewer", result.Approver)
	t.Logf("run %s: %s", runID, result.Status)
}
