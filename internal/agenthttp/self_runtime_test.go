package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
)

// spec: S109-4
// spec: S324-1
// spec: S324-2
// spec: S159-2
// spec: S159-1
func TestSelfTargetReverifiesAgentModelAtExecution(t *testing.T) {
	for _, tc := range []struct {
		name, model      string
		endpoint         string
		self             bool
		wantCalls        int32
		wantErr          bool
		spent, remaining float64
	}{
		{"pinned model", "claude-sonnet-5-6", "http://model-gateway:8088", true, 1, false, 0, 5},
		{"prior spend", "claude-sonnet-5-6", "http://model-gateway:8088", true, 1, false, 3.5, 1.5},
		{"no allowance", "claude-sonnet-5-6", "http://model-gateway:8088", true, 1, false, 9, 0},
		{"previous local model", "qwen3.8:27b", "http://model-gateway:8088", true, 0, true, 0, 0},
		{"gateway bypassed", "claude-sonnet-5-6", "https://api.anthropic.com", true, 0, true, 0, 0},
		{"wrong port", "claude-sonnet-5-6", "http://model-gateway:9999", true, 0, true, 0, 0},
		{"drift ignored for ordinary targets", "claude-sonnet-5-5", "http://model-gateway:8088", false, 1, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			var invocations atomic.Int32
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ping":
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "Healthy", "model": map[string]string{
						"provider": "anthropic", "model_id": tc.model, "base_url": tc.endpoint}})
				case "/invocations":
					invocations.Add(1)
					var p map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
					if tc.self {
						require.InDelta(t, tc.remaining, p["remaining_usd"], 1e-9)
					}
					require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "requirements.txt"), []byte("requests==2.32.3\n"), 0o644))
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 0.0, "model": "ollama/test", "summary": "bumped"})
				}
			}))
			t.Cleanup(agent.Close)
			f.runner.AgentURL = agent.URL
			w := wo()
			if tc.self {
				w.Target.Repo = killswitch.DefaultSelfRepo
				w.Plan.Contracts = []string{"issue:" + killswitch.DefaultSelfRepo + "#159", "spec:docs/specs/159-self-runtime.md"}
			}
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w, SpentUSD: tc.spent})
			require.Equal(t, tc.wantCalls, invocations.Load())
			if tc.wantErr {
				require.Equal(t, "SelfRuntimeDrift", nonRetryableType(err))
				return
			}
			require.NoError(t, err)
		})
	}
}

// spec: S324-6
func TestSelfStreamAccounting(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		cost       float64
		known      bool
	}{
		{"first stream", `{"cost_lower_bound_usd":0}`, 500, 0, false},
		{"later stream", `{"cost_lower_bound_usd":0.009}`, 500, 0.009, false},
		{"known failure", `{"cost_usd":0.009}`, 500, 0.009, true},
		{"incomplete success", `{"status":"completed","cost_lower_bound_usd":0.009}`, 200, 0.009, false},
		{"missing cost", `{"status":"completed"}`, 200, 0, false},
	} {
		for _, op := range []string{"run", "autofix"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				f := newFixture(t)
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/ping" {
						_, _ = w.Write([]byte(`{"status":"Healthy","model":{"provider":"anthropic","model_id":"claude-sonnet-5-6","base_url":"http://model-gateway:8088"}}`))
						return
					}
					calls.Add(1)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				t.Cleanup(srv.Close)
				f.runner.AgentURL = srv.URL
				w := wo()
				w.Target.Repo = killswitch.DefaultSelfRepo
				w.Plan.Contracts = []string{"issue:" + killswitch.DefaultSelfRepo + "#324", "spec:docs/specs/324-self-hosted-sonnet.md"}
				var err error
				if op == "run" {
					_, err = f.runner.Run(t.Context(), playbook.AgentRequest{WorkOrder: w})
				} else {
					_, err = f.runner.AutoFix(t.Context(), playbook.AutoFixRequest{WorkOrder: w, Agent: playbook.AgentResult{Branch: "main"}, Attempt: 1})
				}
				require.Error(t, err)
				require.EqualValues(t, 1, calls.Load())
				cost, ok := attemptCost(t, err)
				require.True(t, ok)
				require.Equal(t, playbook.AttemptCost{CostUSD: tc.cost, Known: tc.known}, cost)
			})
		}
	}
}
