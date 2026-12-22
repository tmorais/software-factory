package agenthttp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

// spec: S222-2
// The agent's answer for a local run over its cap goes through the real runner and workflow.
func TestLocalRunOverCapHaltsBeforeLand(t *testing.T) {
	f := newFixture(t)
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "requirements.txt"), []byte("requests==2.32.3\n"), 0o644))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "budget-exceeded: spent $0.01 of $0.01", "cost_usd": 0.013, "model": "ollama/test"})
	}
	w := wo()
	w.Policy.Budget.MaxUSD = 0.01

	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	store, audit := workorder.NewMemoryStore(), &fakes.Audit{}
	_, err := store.Create(t.Context(), w)
	require.NoError(t, err)
	env.RegisterWorkflow(playbook.Workflow)
	env.RegisterActivity(&playbook.Activities{P: playbook.Ports{
		Agent: f.runner, CI: &fakes.CI{}, Risk: fakes.Risk{Level: workorder.RiskLow}, Lander: fakes.Lander{},
		Kill: killswitch.Static{}, Audit: audit, Store: store,
	}})
	env.ExecuteWorkflow(playbook.Workflow, playbook.Input{WorkOrder: w, Config: playbook.DefaultConfig()})
	require.NoError(t, env.GetWorkflowError())
	var st playbook.State
	require.NoError(t, env.GetWorkflowResult(&st))

	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Equal(t, "budget exceeded: spent $0.01 of $0.01", st.Reason)
	require.InDelta(t, 0.013, st.SpentUSD, 1e-9)
	require.Len(t, f.agentReq, 1, "halted after the first token-spending step")
	require.False(t, remoteHasBranch(f, "factory/"+w.ID))
	require.Empty(t, f.ghCalls, "no PR")
	for _, e := range audit.Events {
		require.NotContains(t, []string{"agent.completed", "checks.passed", "workorder.landed"}, e.Type)
	}
}

// spec: S222-4
func TestPRBodyLabelsNominalLocalCost(t *testing.T) {
	for model, want := range map[string]string{
		"ollama/test":                 "cost $0.0258 (nominal local-model price, not money billed)\n",
		"anthropic/a → ollama/b":      "cost $0.0258 (includes a nominal local-model cost, not money billed)\n",
		"anthropic/claude-sonnet-5-5": "cost $0.0258\n",
	} {
		require.Contains(t, prBody(wo(), agentResponse{Model: model, CostUSD: 0.0258}, ""), want, model)
	}
}
