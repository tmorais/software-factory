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
// spec: S159-1
func TestSelfTargetReverifiesAgentModelAtExecution(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		endpoint    string
		self        bool
		wantCalls   int32
		wantErr     bool
	}{
		{"pinned model", "claude-sonnet-5-6", "http://model-gateway:8088", true, 1, false},
		{"previous local model", "qwen3.8:27b", "http://model-gateway:8088", true, 0, true},
		{"gateway bypassed", "claude-sonnet-5-6", "https://api.anthropic.com", true, 0, true},
		{"wrong port", "claude-sonnet-5-6", "http://model-gateway:9999", true, 0, true},
		{"drift ignored for ordinary targets", "claude-sonnet-5-5", "http://model-gateway:8088", false, 1, false},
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
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.Equal(t, tc.wantCalls, invocations.Load())
			if tc.wantErr {
				require.Equal(t, "SelfRuntimeDrift", nonRetryableType(err))
				return
			}
			require.NoError(t, err)
		})
	}
}
