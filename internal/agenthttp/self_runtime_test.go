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
		self        bool
		wantCalls   int32
		wantErr     bool
	}{
		{"pinned local", "qwen3.8:27b", true, 1, false},
		{"drifted model", "llama3.1:8b", true, 0, true},
		{"drift ignored for ordinary targets", "llama3.1:8b", false, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			var invocations atomic.Int32
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ping":
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "Healthy", "model": map[string]string{
						"provider": "ollama", "model_id": tc.model, "ollama_host": "http://host.docker.internal:11434"}})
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
